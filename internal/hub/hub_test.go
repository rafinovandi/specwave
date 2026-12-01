package hub

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/event"
)

var baseTS = time.Date(2026, 11, 30, 3, 14, 15, 0, time.UTC)

// gen returns a deterministic, strictly increasing id generator.
func gen() *event.Generator {
	return event.NewGenerator(func() time.Time { return baseTS }, bytes.NewReader(make([]byte, 1<<20)))
}

func mk(g *event.Generator, session string, kind event.Kind) event.Event {
	return event.Event{
		V: event.SchemaVersion, ID: g.New(), TS: baseTS, Harness: "claude-code",
		SessionID: session, Agent: event.Agent{ID: event.MainAgentID}, Kind: kind,
		Payload: json.RawMessage(`{"type":"turn_end","text":"line one\nline two"}`),
	}
}

func recv(t *testing.T, c *Client) Frame {
	t.Helper()
	select {
	case f, ok := <-c.Frames():
		if !ok {
			t.Fatalf("frames closed (%v), want a frame", c.Reason())
		}
		return f
	case <-time.After(5 * time.Second):
		t.Fatal("no frame within 5 s")
	}
	return Frame{}
}

func wantClosed(t *testing.T, c *Client, reason CloseReason) {
	t.Helper()
	for {
		select {
		case _, ok := <-c.Frames():
			if ok {
				continue // drain what was buffered before the close
			}
			if got := c.Reason(); got != reason {
				t.Fatalf("closed with %v, want %v", got, reason)
			}
			return
		case <-time.After(5 * time.Second):
			t.Fatalf("frames not closed within 5 s, want %v", reason)
		}
	}
}

func wantOpen(t *testing.T, c *Client) {
	t.Helper()
	if got := c.Reason(); got != Open {
		t.Fatalf("client closed with %v, want open", got)
	}
}

func TestEncode(t *testing.T) {
	g := gen()
	e := mk(g, "s1", event.KindNote)
	f, err := Encode(e)
	if err != nil {
		t.Fatal(err)
	}
	if f.ID != e.ID {
		t.Errorf("frame id %q, want %q", f.ID, e.ID)
	}
	lines := strings.Split(string(f.Data), "\n")
	if len(lines) != 5 || lines[3] != "" || lines[4] != "" {
		t.Fatalf("frame is not one message ending in a blank line: %q", f.Data)
	}
	if lines[0] != "id: "+e.ID || lines[1] != "event: crew" || !strings.HasPrefix(lines[2], "data: ") {
		t.Fatalf("frame fields: %q", lines[:3])
	}
	got, err := event.Decode([]byte(strings.TrimPrefix(lines[2], "data: ")))
	if err != nil {
		t.Fatal(err)
	}
	want, _ := e.MarshalJSON()
	back, _ := got.MarshalJSON()
	if !bytes.Equal(back, want) {
		t.Errorf("data does not round-trip:\n got %s\nwant %s", back, want)
	}

	bad := []struct {
		name string
		e    event.Event
	}{
		{"empty id", func() event.Event { x := e; x.ID = ""; return x }()},
		{"lower-case id", func() event.Event { x := e; x.ID = strings.ToLower(e.ID); return x }()},
		{"id with newline", func() event.Event { x := e; x.ID = e.ID[:25] + "\n"; return x }()},
		{"invalid payload", func() event.Event { x := e; x.Payload = json.RawMessage(`{`); return x }()},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Encode(tt.e); err == nil {
				t.Fatal("Encode accepted it")
			}
		})
	}
}

func TestResyncAndPing(t *testing.T) {
	for _, r := range []string{ResyncBehind, ResyncUnknownID, ResyncSession} {
		got := string(Resync(r))
		want := "event: resync\ndata: {\"reason\":\"" + r + "\"}\n\n"
		if got != want {
			t.Errorf("Resync(%q) = %q, want %q", r, got, want)
		}
		if strings.Contains(got, "id:") {
			t.Errorf("Resync(%q) carries an id line", r)
		}
	}
	if string(Ping) != ": ping\n\n" {
		t.Errorf("Ping = %q", Ping)
	}
}

func TestPublishReachesOnlyTheSessionsClients(t *testing.T) {
	h := New(Options{})
	g := gen()
	a, _ := h.Subscribe("s1")
	b, _ := h.Subscribe("s2")
	e := mk(g, "s1", event.KindToolPre)
	h.Publish(e, nil)
	if f := recv(t, a); f.ID != e.ID {
		t.Fatalf("s1 client got %q, want %q", f.ID, e.ID)
	}
	select {
	case f := <-b.Frames():
		t.Fatalf("s2 client got %q", f.ID)
	default:
	}
	if s := h.Stats(); s.Published != 1 || s.Evicted != 0 {
		t.Errorf("stats %+v", s)
	}
}

func TestPublishWithoutClientsOrSession(t *testing.T) {
	h := New(Options{})
	g := gen()
	h.Publish(mk(g, "s1", event.KindToolPre), nil) // nobody listens
	if s := h.Stats(); s.Published != 0 || s.Rejected != 0 {
		t.Errorf("stats after unheard publish %+v", s)
	}
	h.Publish(mk(g, "", event.KindToolPre), nil)
	if s := h.Stats(); s.Rejected != 1 {
		t.Errorf("stats after session-less publish %+v", s)
	}
	c, _ := h.Subscribe("s1")
	bad := mk(g, "s1", event.KindToolPre)
	bad.ID = "x"
	h.Publish(bad, nil)
	if s := h.Stats(); s.Rejected != 2 {
		t.Errorf("stats after bad id %+v", s)
	}
	select {
	case f := <-c.Frames():
		t.Fatalf("unencodable event sent: %q", f.Data)
	default:
	}
}

// Spec: Slow clients do not stall the pipeline (NFR-02, NFR-05). One client
// never reads while 1,000 events are published: it is evicted, the other
// client receives all of them, and Publish never blocks.
func TestSlowClientEvicted_NFR05(t *testing.T) {
	h := New(Options{Buffer: 256})
	g := gen()
	stalled, _ := h.Subscribe("s1")
	reader, _ := h.Subscribe("s1")

	const n, batch = 1000, 100
	var read atomic.Int64
	got := make(chan []string, 1)
	go func() {
		var ids []string
		for f := range reader.Frames() {
			ids = append(ids, f.ID)
			read.Add(1)
			if len(ids) == n {
				break
			}
		}
		got <- ids
	}()

	// The reader is paced like a live tab (it never falls a buffer behind:
	// each batch waits until it caught up), the stalled client never reads.
	var want []string
	var total, worst time.Duration
	for i := range n {
		e := mk(g, "s1", event.KindToolPost)
		want = append(want, e.ID)
		t0 := time.Now()
		h.Publish(e, nil)
		d := time.Since(t0)
		total += d
		worst = max(worst, d)
		if (i+1)%batch == 0 {
			deadline := time.Now().Add(10 * time.Second)
			for read.Load() < int64(i+1) && time.Now().Before(deadline) {
				time.Sleep(time.Millisecond)
			}
		}
	}

	wantClosed(t, stalled, Evicted)
	select {
	case ids := <-got:
		if strings.Join(ids, ",") != strings.Join(want, ",") {
			t.Fatalf("reader got %d events, want all %d in order", len(ids), n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("reader did not receive all events")
	}
	if s := h.Stats(); s.Evicted != 1 {
		t.Errorf("evicted = %d, want 1", s.Evicted)
	}
	if h.Viewers() != 1 {
		t.Errorf("viewers = %d, want 1", h.Viewers())
	}
	t.Logf("1,000 publishes in %v, slowest %v", total, worst)
	// Publish is a non-blocking send. Without -race it stays far under the
	// 20 ms hook budget (NFR-01); with -race on a loaded host only a real
	// block (the stalled client never reads, so it would last forever) fails.
	limit := 20 * time.Millisecond
	if raceEnabled {
		limit = time.Second
	}
	if worst > limit {
		t.Errorf("slowest Publish %v, want < %v", worst, limit)
	}
}

// Spec: Viewer count (FR-60, FR-61 seam).
func TestViewerCount(t *testing.T) {
	h := New(Options{})
	n, changed := h.ViewerState()
	if n != 0 {
		t.Fatalf("viewers = %d, want 0", n)
	}
	a, _ := h.Subscribe("s1")
	select {
	case <-changed:
	default:
		t.Fatal("ViewerState channel not closed on connect")
	}
	b, _ := h.SubscribeCurrent("s1")
	if got := h.Viewers(); got != 2 {
		t.Fatalf("viewers = %d, want 2", got)
	}
	n, changed = h.ViewerState()
	a.Close()
	select {
	case <-changed:
	default:
		t.Fatal("ViewerState channel not closed on disconnect")
	}
	if got := h.Viewers(); got != 1 || n != 2 {
		t.Fatalf("viewers = %d (was %d), want 1", got, n)
	}
	a.Close() // idempotent
	if got := h.Viewers(); got != 1 {
		t.Fatalf("viewers after second Close = %d, want 1", got)
	}
	_, changed = h.ViewerState()
	b.Close()
	<-changed
	if got := h.Viewers(); got != 0 {
		t.Fatalf("viewers = %d, want 0", got)
	}
}

func TestCurrentSession(t *testing.T) {
	g := gen()
	tests := []struct {
		name     string
		fallback string
		publish  []event.Event
		want     string
	}{
		{"none", "", nil, ""},
		{"fallback claims", "old", nil, "old"},
		{"first published", "", []event.Event{mk(g, "s1", event.KindToolPre)}, "s1"},
		{"other session's tool event keeps current", "s1", []event.Event{mk(g, "s2", event.KindToolPre)}, "s1"},
		{"session.start switches", "s1", []event.Event{mk(g, "s2", event.KindSessionStart)}, "s2"},
		{"session.start of current keeps", "s1", []event.Event{mk(g, "s1", event.KindSessionStart)}, "s1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(Options{})
			if tt.fallback != "" {
				c, _ := h.SubscribeCurrent(tt.fallback)
				defer c.Close()
			}
			for _, e := range tt.publish {
				h.Publish(e, nil)
			}
			if got := h.Current(); got != tt.want {
				t.Fatalf("Current = %q, want %q", got, tt.want)
			}
		})
	}
}

// Seed sets the current session only while none is current: a seeded hub
// keeps it through another session's first event, and a later seed, a
// fallback, or a closed hub changes nothing (ARCHITECTURE §8).
func TestSeed(t *testing.T) {
	g := gen()
	tests := []struct {
		name   string
		before func(h *Hub)
		seed   string
		after  func(h *Hub)
		want   string
	}{
		{"empty seed", nil, "", nil, ""},
		{"seed sets", nil, "newest", nil, "newest"},
		{"older session's first event keeps the seed", nil, "newest",
			func(h *Hub) { h.Publish(mk(g, "older", event.KindToolPre), nil) }, "newest"},
		{"session.start after the seed switches", nil, "newest",
			func(h *Hub) { h.Publish(mk(g, "older", event.KindSessionStart), nil) }, "older"},
		{"fallback after the seed is ignored", nil, "newest",
			func(h *Hub) {
				c, _ := h.SubscribeCurrent("other")
				if c.Session() != "newest" {
					t.Errorf("follower bound to %q, want newest", c.Session())
				}
				c.Close()
			}, "newest"},
		{"seed after a publish keeps current", func(h *Hub) { h.Publish(mk(g, "s1", event.KindToolPre), nil) }, "newest", nil, "s1"},
		{"second seed ignored", func(h *Hub) { h.Seed("first") }, "second", nil, "first"},
		{"closed hub ignores the seed", func(h *Hub) { h.Close() }, "newest", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(Options{})
			if tt.before != nil {
				tt.before(h)
			}
			h.Seed(tt.seed)
			if tt.after != nil {
				tt.after(h)
			}
			if got := h.Current(); got != tt.want {
				t.Fatalf("Current = %q, want %q", got, tt.want)
			}
		})
	}
}

// A follower bound to no session (SubscribeCurrent with nothing current)
// is closed with SessionChanged when a seed sets one, as when the first
// session is published.
func TestSeedClosesFollowerWithoutSession(t *testing.T) {
	h := New(Options{})
	c, _ := h.SubscribeCurrent("")
	h.Seed("s1")
	wantClosed(t, c, SessionChanged)
}

// A client following the current session is closed with SessionChanged
// when another session starts; a client bound to a named session is not.
func TestSessionSwitchClosesFollowers(t *testing.T) {
	h := New(Options{})
	g := gen()
	follow, _ := h.SubscribeCurrent("s1")
	named, _ := h.Subscribe("s1")
	if follow.Session() != "s1" || named.Session() != "s1" {
		t.Fatalf("bound to %q and %q", follow.Session(), named.Session())
	}
	h.Publish(mk(g, "s2", event.KindSessionStart), nil)
	wantClosed(t, follow, SessionChanged)
	wantOpen(t, named)
	if h.Current() != "s2" {
		t.Fatalf("Current = %q", h.Current())
	}
	again, _ := h.SubscribeCurrent("s1")
	if again.Session() != "s2" {
		t.Fatalf("new follower bound to %q, want s2", again.Session())
	}
}

// A follower that connected before any session existed is switched to the
// first session published.
func TestFollowerWithoutSession(t *testing.T) {
	h := New(Options{})
	g := gen()
	c, _ := h.SubscribeCurrent("")
	if c.Session() != "" {
		t.Fatalf("bound to %q", c.Session())
	}
	h.Publish(mk(g, "s1", event.KindToolPre), nil)
	wantClosed(t, c, SessionChanged)
}

func TestClose(t *testing.T) {
	h := New(Options{})
	g := gen()
	a, _ := h.Subscribe("s1")
	b, _ := h.SubscribeCurrent("s2")
	h.Close()
	wantClosed(t, a, Closed)
	wantClosed(t, b, Closed)
	if h.Viewers() != 0 {
		t.Errorf("viewers = %d after Close", h.Viewers())
	}
	if _, err := h.Subscribe("s1"); !errors.Is(err, ErrClosed) {
		t.Errorf("Subscribe after Close: %v", err)
	}
	if _, err := h.SubscribeCurrent(""); !errors.Is(err, ErrClosed) {
		t.Errorf("SubscribeCurrent after Close: %v", err)
	}
	h.Publish(mk(g, "s1", event.KindSessionStart), nil) // no panic, no effect
	h.Close()                                           // idempotent
	a.Close()                                           // safe after Close
	if h.Current() != "s2" {
		t.Errorf("Current changed after Close: %q", h.Current())
	}
}

func TestCloseReasonString(t *testing.T) {
	for r, want := range map[CloseReason]string{
		Open: "open", Unsubscribed: "unsubscribed", Evicted: "evicted",
		SessionChanged: "session-changed", Closed: "closed", CloseReason(9): "CloseReason(9)",
	} {
		if got := r.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", int(r), got, want)
		}
	}
}

// Concurrent publishers, subscribers and closers under -race. Each
// session's events reach a reading client in publish order.
func TestConcurrentUse(t *testing.T) {
	h := New(Options{Buffer: 64})
	const sessions, perSession = 4, 300
	var wg sync.WaitGroup
	gens := make([]*event.Generator, sessions)
	for i := range gens {
		gens[i] = gen()
	}
	readers := make([]*Client, sessions)
	for i := range readers {
		readers[i], _ = h.Subscribe(fmt.Sprintf("s%d", i))
	}
	results := make([]chan []string, sessions)
	for i, c := range readers {
		results[i] = make(chan []string, 1)
		go func(c *Client, out chan<- []string) {
			var ids []string
			for f := range c.Frames() {
				ids = append(ids, f.ID)
			}
			out <- ids
		}(c, results[i])
	}
	want := make([][]string, sessions)
	for i := range sessions {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for range perSession {
				e := mk(gens[i], fmt.Sprintf("s%d", i), event.KindToolPre)
				want[i] = append(want[i], e.ID)
				h.Publish(e, nil)
			}
		}(i)
	}
	// Churn: clients come and go, some never read, while events flow.
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 50 {
				c, err := h.SubscribeCurrent("s0")
				if err != nil {
					return
				}
				_, _ = h.ViewerState()
				if j%2 == 0 {
					c.Close()
				}
			}
		}()
	}
	wg.Wait()
	h.Close()
	for i := range sessions {
		ids := <-results[i]
		// A reader may be evicted under -race scheduling; what it got must
		// be a prefix of the published order.
		if len(ids) > len(want[i]) || strings.Join(ids, ",") != strings.Join(want[i][:len(ids)], ",") {
			t.Errorf("session %d: received ids are not a prefix of the publish order", i)
		}
	}
}

// BenchmarkPublish10Clients measures one Publish fanned out to ten clients
// (NFR-02), with the pipeline's encoded line and with the hub encoding.
// Buffers hold every frame, so no client is evicted and every publish
// really fans out.
func BenchmarkPublish10Clients(b *testing.B) {
	for _, withData := range []bool{true, false} {
		name := "hub-encodes"
		if withData {
			name = "pipeline-data"
		}
		b.Run(name, func(b *testing.B) {
			h := New(Options{Buffer: b.N + 1})
			g := gen()
			var wg sync.WaitGroup
			for range 10 {
				c, _ := h.Subscribe("s1")
				wg.Add(1)
				go func() {
					defer wg.Done()
					for range c.Frames() {
					}
				}()
			}
			e := mk(g, "s1", event.KindToolPre)
			var data []byte
			if withData {
				data, _ = e.MarshalJSON()
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				h.Publish(e, data)
			}
			b.StopTimer()
			if s := h.Stats(); s.Evicted != 0 || s.Published != uint64(b.N) {
				b.Fatalf("stats %+v after %d publishes", s, b.N)
			}
			h.Close()
			wg.Wait()
		})
	}
}

// The pipeline passes the bytes it appended; the frame is built from them
// and is identical to the one Encode (the replay path) builds.
func TestPublishWithPipelineData(t *testing.T) {
	h := New(Options{})
	g := gen()
	c, _ := h.Subscribe("s1")
	e := mk(g, "s1", event.KindToolPre)
	data, err := e.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	h.Publish(e, data)
	want, _ := Encode(e)
	if f := recv(t, c); f.ID != e.ID || !bytes.Equal(f.Data, want.Data) {
		t.Fatalf("frame from data:\n%s\nwant\n%s", f.Data, want.Data)
	}
	for name, bad := range map[string][]byte{
		"empty":     {},
		"two lines": []byte("{\"a\":1}\n{\"b\":2}"),
		"CR":        []byte("{}\r"),
	} {
		before := h.Stats().Rejected
		h.Publish(mk(g, "s1", event.KindToolPre), bad)
		if h.Stats().Rejected != before+1 {
			t.Errorf("%s data not rejected", name)
		}
	}
	select {
	case f := <-c.Frames():
		t.Fatalf("bad data sent: %q", f.Data)
	default:
	}
}
