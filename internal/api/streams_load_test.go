//go:build unix

package api

// The NFR-01 load profile with 10 SSE clients and one stalled client
// (add-state-stream-api task 4.2). It began as the stage 5 QA gate's probe
// (finding Q2) and is the only test that runs the hook load with the hub
// wired as serve wires it. Unix only: the stalled client's SetsockoptInt
// takes a syscall.Handle on Windows. The stalled-client eviction is asserted
// only for a load of a minute or more (-hook-load=60s, the spec scenario):
// in the default 3 s run the stalled session gets about 120 frames, fewer
// than the hub's 256-frame buffer plus the socket buffers hold, so no
// eviction is due and the test only logs that.
//
// Requirements checked: NFR-01 (hook acknowledgement p99 < 20 ms with the
// hub wired as serve wires it), NFR-02 (10 SSE clients, RSS < 150 MB where
// measurable), NFR-05 and spec "Slow clients do not stall the pipeline ›
// Stalled tab" (one client never reads; hook latency stays within NFR-01;
// the others receive every event), FR-83 / spec "Resume from Last-Event-ID"
// (each reader gets every event of its session exactly once, in log order,
// reconnecting with Last-Event-ID set to the last frame it applied if it is evicted),
// G3 (event to SSE client < 1 s).
//
// After the rebase onto add-parent-correlation the correlator logs and
// publishes derived events (msg.*, spawn_unmatched notes) that were never
// submitted; the FR-11 counts allow for them as TestHookLoad_NFR01 does.

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/enrich/correlate"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/hub"
	"github.com/santekno/specwave/internal/store"
)

// streamReader is one dashboard-like SSE client pinned to a session. When its
// stream ends it reconnects with Last-Event-ID, as EventSource does.
type streamReader struct {
	session string

	mu         sync.Mutex
	ids        []string
	lat        []time.Duration // frame arrival minus the event's ts, first connection only
	reconnects int
	resyncs    []string
	badStatus  int
	errs       int
}

func (r *streamReader) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.ids)
}

func (r *streamReader) run(ctx context.Context, client *http.Client, base string, ready chan<- struct{}) {
	last := ""
	first := true
	for ctx.Err() == nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/stream?session="+r.session, nil)
		if err != nil {
			return
		}
		req.Header.Set("Authorization", "Bearer "+goodToken)
		if last != "" {
			req.Header.Set("Last-Event-ID", last)
		}
		res, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			r.mu.Lock()
			r.errs++
			r.mu.Unlock()
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if res.StatusCode != http.StatusOK {
			r.mu.Lock()
			r.badStatus++
			r.mu.Unlock()
			_ = res.Body.Close()
			time.Sleep(50 * time.Millisecond)
			continue
		}
		if ready != nil {
			ready <- struct{}{}
			ready = nil
		}
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
		var id, kind, data string
		for sc.Scan() {
			line := sc.Text()
			switch {
			case line == "":
				switch kind {
				case "crew":
					now := time.Now()
					r.mu.Lock()
					r.ids = append(r.ids, id)
					if first {
						if ts, ok := frameTS(data); ok {
							r.lat = append(r.lat, now.Sub(ts))
						}
					}
					r.mu.Unlock()
					last = id
				case "resync":
					r.mu.Lock()
					r.resyncs = append(r.resyncs, data)
					r.mu.Unlock()
				}
				id, kind, data = "", "", ""
			case strings.HasPrefix(line, "id: "):
				id = line[4:]
			case strings.HasPrefix(line, "event: "):
				kind = line[7:]
			case strings.HasPrefix(line, "data: "):
				data = line[6:]
			}
		}
		_ = res.Body.Close()
		if ctx.Err() != nil {
			return
		}
		r.mu.Lock()
		r.reconnects++
		r.mu.Unlock()
		first = false
	}
}

// frameTS returns the top-level ts of a crew frame's data (the canonical
// encoding writes v, id, ts before payload, so the first match is it).
func frameTS(data string) (time.Time, bool) {
	i := strings.Index(data, `"ts":"`)
	if i < 0 {
		return time.Time{}, false
	}
	rest := data[i+len(`"ts":"`):]
	j := strings.IndexByte(rest, '"')
	if j < 0 {
		return time.Time{}, false
	}
	ts, err := time.Parse(time.RFC3339Nano, rest[:j])
	return ts, err == nil
}

func TestHookLoadWithStreams_NFR01_NFR02(t *testing.T) {
	if testing.Short() {
		t.Skip("load test skipped in -short mode")
	}
	const (
		agents  = 20
		rate    = 200 // events per second, all agents together
		readers = 10  // NFR-02: 10 SSE clients
	)
	// loadBodies re-keys the fixtures to load-0..load-3; secretPayload's
	// bodies (1 MiB and 4 KiB) are session s-big. Two readers per session.
	sessions := []string{"load-0", "load-1", "load-2", "load-3", "s-big"}

	dir := t.TempDir()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Store.CaptureContent = true
	var redacted atomic.Int64
	events := hub.New(hub.Options{})
	in, err := NewIngest(IngestOptions{Config: cfg, HashKey: testKey, Store: st, Publisher: events,
		redact: countingRedactor(redactorFor(testKey), &redacted)})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	// Composed as cmd/specwave/serve.go does.
	h := NewHandler(Options{Port: port, Token: goodToken, Ingest: in, Hub: events, Store: st, Live: in.Pipeline()})
	var smu sync.Mutex
	var server []time.Duration // hook handler time only
	timed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, HookPathPrefix) {
			h.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		h.ServeHTTP(w, r)
		d := time.Since(start)
		smu.Lock()
		server = append(server, d)
		smu.Unlock()
	})
	srv := &http.Server{Handler: timed, ReadHeaderTimeout: 5 * time.Second}
	srv.RegisterOnShutdown(events.Close)
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = srv.Serve(ln)
	}()
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	url := base + "/v1/hooks/claude-code"

	// 10 reading clients, connected before the load.
	rctx, rcancel := context.WithCancel(context.Background())
	defer rcancel()
	streamClient := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 32}}
	ready := make(chan struct{}, readers)
	var rs []*streamReader
	var rwg sync.WaitGroup
	for i := 0; i < readers; i++ {
		r := &streamReader{session: sessions[i%len(sessions)]}
		rs = append(rs, r)
		rwg.Add(1)
		go func() {
			defer rwg.Done()
			r.run(rctx, streamClient, base, ready)
		}()
	}
	for i := 0; i < readers; i++ {
		select {
		case <-ready:
		case <-time.After(10 * time.Second):
			t.Fatalf("only %d of %d stream clients connected", i, readers)
		}
	}
	// One stalled tab on load-0: opens the stream and never reads. A small
	// receive buffer makes its socket fill as a real stalled tab's would.
	stallDialer := net.Dialer{Control: func(_, _ string, c syscall.RawConn) error {
		var serr error
		if err := c.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, 4096)
		}); err != nil {
			return err
		}
		return serr
	}}
	conn, err := stallDialer.Dial("tcp", "127.0.0.1:"+strconv.Itoa(port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("GET /v1/stream?session=load-0 HTTP/1.1\r\nHost: 127.0.0.1:" + strconv.Itoa(port) +
		"\r\nAuthorization: Bearer " + goodToken + "\r\n\r\n")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "11 viewers", func() bool { return events.Viewers() == readers+1 })

	bodies := loadBodies(t, agents)
	big := secretPayload(t, MaxHookBody)
	small := secretPayload(t, 4<<10)
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: agents * 2}, Timeout: 5 * time.Second}

	var (
		mu        sync.Mutex
		samples   []time.Duration
		bigSample []time.Duration
		bad       atomic.Int64
		sent      atomic.Int64
		peak      atomic.Uint64
	)
	baseline := settleHeap() // the peak below is this load's, not earlier tests' garbage
	stopSampler, samplerDone := make(chan struct{}), make(chan struct{})
	stopSampling := sync.OnceFunc(func() { close(stopSampler); <-samplerDone })
	defer stopSampling()
	go func() {
		defer close(samplerDone)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			if r := goResident(); r > peak.Load() {
				peak.Store(r)
			}
			select {
			case <-stopSampler:
				return
			case <-tick.C:
			}
		}
	}()

	deadline := time.Now().Add(*hookLoad)
	interval := time.Second * agents / rate
	var wg sync.WaitGroup
	for a := 0; a < agents; a++ {
		wg.Add(1)
		go func(a int) {
			defer wg.Done()
			tick := time.NewTicker(interval)
			defer tick.Stop()
			time.Sleep(time.Duration(a) * interval / agents)
			for i := 0; time.Now().Before(deadline); i++ {
				<-tick.C
				body := bodies[a][i%len(bodies[a])]
				isBig := a == 0 && i%10 == 0
				if isBig {
					body = big
				} else if a == 1 && i%10 == 0 {
					body = small
				}
				start := time.Now()
				res, err := client.Post(url, "application/json", bytes.NewReader(body))
				d := time.Since(start)
				sent.Add(1)
				if err != nil {
					bad.Add(1)
					continue
				}
				b, _ := io.ReadAll(res.Body)
				_ = res.Body.Close()
				if res.StatusCode != http.StatusOK || string(b) != "{}" {
					bad.Add(1)
				}
				mu.Lock()
				if isBig {
					bigSample = append(bigSample, d)
				} else {
					samples = append(samples, d)
				}
				mu.Unlock()
			}
		}(a)
	}
	wg.Wait()

	// Drain: every accepted event processed (appended and published).
	var stats = in.Pipeline().Stats()
	drainBy := time.Now().Add(30 * time.Second)
	prev := ^uint64(0)
	for {
		stats = in.Pipeline().Stats()
		if stats.Appended+stats.AppendFailed >= stats.Accepted && stats.Appended == prev {
			break
		}
		if time.Now().After(drainBy) {
			t.Fatalf("pipeline did not drain: %+v", stats)
		}
		prev = stats.Appended
		time.Sleep(300 * time.Millisecond)
	}
	stopSampling()

	// The log of each session, read back while the store is open.
	logIDs := map[string][]string{}
	var logged, derived uint64
	for _, s := range sessions {
		err := st.ReadAfterFunc(s, "", func(e event.Event) error {
			logIDs[s] = append(logIDs[s], e.ID)
			logged++
			if strings.HasPrefix(e.RawRef, correlate.DerivedRefPrefix) {
				derived++
			}
			if strings.Contains(string(e.Payload), fakeSecret) {
				return fmt.Errorf("SEC-06: secret in the log: event %s", e.ID)
			}
			return nil
		})
		if err != nil {
			t.Errorf("read %s: %v", s, err)
		}
	}
	// Every reader catches up with its session's log.
	catchBy := time.Now().Add(30 * time.Second)
	for _, r := range rs {
		for r.count() < len(logIDs[r.session]) && time.Now().Before(catchBy) {
			time.Sleep(10 * time.Millisecond)
		}
	}
	time.Sleep(300 * time.Millisecond) // let any duplicate arrive
	evictedDuringLoad := events.Stats().Evicted

	// Stalled client: its connection must have been ended by the server.
	// Not evicted (a short run), it is still open: do not wait 15 s for it.
	stallWait := 15 * time.Second
	if evictedDuringLoad == 0 {
		stallWait = time.Second
	}
	_ = conn.SetReadDeadline(time.Now().Add(stallWait))
	stalledBytes, stalledErr := io.Copy(io.Discard, conn)

	rcancel()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Errorf("shutdown: %v", err)
	}
	<-served
	rwg.Wait()
	if err := in.Close(ctx); err != nil {
		t.Fatal(err)
	}

	all := append(append([]time.Duration(nil), samples...), bigSample...)
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	sort.Slice(server, func(i, j int) bool { return server[i] < server[j] })
	pct := func(s []time.Duration, p float64) time.Duration {
		if len(s) == 0 {
			return 0
		}
		return s[int(float64(len(s)-1)*p)]
	}
	var lat []time.Duration
	totalFrames, reconnects := 0, 0
	for _, r := range rs {
		lat = append(lat, r.lat...)
		totalFrames += len(r.ids)
		reconnects += r.reconnects
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	hs := events.Stats()
	t.Logf("NFR-01 load with %d SSE readers + 1 stalled: %s, %d agents, %d requests (%d of 1 MiB), %.0f/s; "+
		"round trip p50 %s, p95 %s, p99 %s, max %s; handler p50 %s, p99 %s, max %s; accepted %d, dropped %d, appended %d, logged %d (derived %d), redacted %d; "+
		"frames received %d, reconnects %d, event-to-frame p50 %s, p99 %s, max %s (n=%d); hub published %d, evicted %d (during load %d), rejected %d; "+
		"stalled conn read %d bytes then %v; Go resident baseline %.1f MB, peak %.1f MB; strict %v",
		readers, *hookLoad, agents, sent.Load(), len(bigSample), float64(sent.Load())/hookLoad.Seconds(),
		pct(all, .5), pct(all, .95), pct(all, .99), pct(all, 1), pct(server, .5), pct(server, .99), pct(server, 1),
		stats.Accepted, stats.Dropped, stats.Appended, logged, derived, redacted.Load(),
		totalFrames, reconnects, pct(lat, .5), pct(lat, .99), pct(lat, 1), len(lat), hs.Published, hs.Evicted, evictedDuringLoad, hs.Rejected,
		stalledBytes, stalledErr, float64(baseline)/1e6, float64(peak.Load())/1e6, strictTiming())

	// FR-83 / NFR-02: every reader got exactly its session's log, once each,
	// in log order.
	for i, r := range rs {
		want := logIDs[r.session]
		if strings.Join(r.ids, ",") == strings.Join(want, ",") {
			continue
		}
		seen := map[string]int{}
		dups := 0
		for _, id := range r.ids {
			if seen[id]++; seen[id] == 2 {
				dups++
			}
		}
		missing := 0
		for _, id := range want {
			if seen[id] == 0 {
				missing++
			}
		}
		t.Errorf("FR-83: reader %d (%s): got %d frames, log has %d; %d duplicated, %d missing; reconnects %d, resyncs %q",
			i, r.session, len(r.ids), len(want), dups, missing, r.reconnects, r.resyncs)
	}
	for i, r := range rs {
		if len(r.resyncs) != 0 || r.badStatus != 0 {
			t.Errorf("reader %d (%s): resyncs %q, non-200 %d", i, r.session, r.resyncs, r.badStatus)
		}
	}
	// NFR-05: the stalled tab was disconnected. A short run publishes too
	// few frames to its session to fill the buffers, so only a load of a
	// minute or more asserts the eviction.
	if evictedDuringLoad == 0 {
		if *hookLoad >= time.Minute {
			t.Error("NFR-05: the stalled client was never evicted")
		} else {
			t.Logf("NFR-05: stalled client not evicted in a %s run (asserted from 1m)", *hookLoad)
		}
	} else if ne, ok := stalledErr.(net.Error); ok && ne.Timeout() {
		t.Errorf("NFR-05: the evicted stalled client's connection was still open 15 s after the load: %v", stalledErr)
	}
	if logged-derived != stats.Accepted {
		t.Errorf("FR-11: %d events in the logs (%d derived by the correlator), %d accepted", logged, derived, stats.Accepted)
	}
	if bad.Load() != 0 {
		t.Errorf("NFR-05: %d hook responses were not 200 {}", bad.Load())
	}
	if stats.Dropped != 0 || stats.Appended != stats.Accepted+derived {
		t.Errorf("FR-11: accepted %d, appended %d (%d derived), dropped %d", stats.Accepted, stats.Appended, derived, stats.Dropped)
	}
	if redacted.Load() == 0 {
		t.Error("no secret-bearing event was masked by the redactor")
	}
	if got := float64(sent.Load()) / hookLoad.Seconds(); got < rate*0.8 {
		t.Errorf("offered rate %.0f/s, want about %d/s", got, rate)
	}
	if !raceEnabled && peak.Load() >= nfr02RSSBytes {
		t.Errorf("NFR-02: Go resident peak %.1f MB, want < 150 MB", float64(peak.Load())/1e6)
	}
	if p99 := pct(server, .99); strictTiming() && p99 >= 20*time.Millisecond {
		t.Errorf("NFR-01: handler p99 %s, want < 20 ms", p99)
	}
	if p99 := pct(all, .99); strictTiming() && *hookLoad >= time.Minute && p99 >= 20*time.Millisecond {
		t.Errorf("NFR-01: round-trip p99 %s, want < 20 ms", p99)
	}
	if m := pct(lat, 1); strictTiming() && m >= time.Second {
		t.Errorf("G3: slowest event-to-frame %s, want < 1 s", m)
	}
}
