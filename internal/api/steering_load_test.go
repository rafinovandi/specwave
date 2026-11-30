package api

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/enrich/correlate"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
	"github.com/santekno/specwave/internal/steer"
	"github.com/santekno/specwave/internal/store"
)

// steerLoadNoStop leaves the SubagentStop fixtures out of the steering load,
// so every sub-agent keeps taking notes for the whole run.
var steerLoadNoStop = flag.Bool("steer-load-nostop", false, "TestSteerHookLoad_NFR01 without SubagentStop hooks")

// TestSteerHookLoad_NFR01 (task 6.2, added in stage 5 loop round 3 from the
// stage 5 QA run) is TestHookLoad_NFR01 with interaction.steer on
// (Direct, the mode serve builds) and notes queued for 50 sub-agents and the
// orchestrators through the token-gated route, topped up while the load runs
// (201 or 409 accepted). It checks NFR-01 (hook p99 < 20 ms, handler and
// round trip), FR-68 (the lookup keeps the hook within NFR-01), NFR-05 (every
// hook answer is 200 and {} or a contract note shape), FR-6D / SEC-12 (no
// forbidden field), FR-6B (envelope + verbatim text), SEC-11 (every 201 note
// and every delivery is logged; each note is delivered at most once, to its
// own agent), FR-69 (a stop block only on SubagentStop), FR-11 (every
// accepted event logged once, ids increasing), NFR-02 (partial scale).
// "main" is live in every load session, so its top-up notes get 409
// agent_ambiguous (ARCHITECTURE §7.5 "One target session"). The spec
// length:
//
//	go test -count=1 -v -run 'TestSteerHookLoad_NFR01$' ./internal/api -args -hook-load=60s [-steer-load-nostop]
func TestSteerHookLoad_NFR01(t *testing.T) {
	if testing.Short() {
		t.Skip("load test skipped in -short mode")
	}
	const (
		agents   = 50
		sessions = 4
		rate     = 200 // hook events per second, all agents together
		initial  = 3   // notes queued per sub-agent before the load
		topEvery = 40 * time.Millisecond
	)
	dir := t.TempDir()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Store.CaptureContent = true
	cfg.Interaction.Steer = true
	var redacted atomic.Int64
	in, err := NewIngest(IngestOptions{Config: cfg, HashKey: testKey, Store: st,
		redact: countingRedactor(redactorFor(testKey), &redacted)})
	if err != nil {
		t.Fatal(err)
	}
	if in.steering() == nil || in.steering().q.Mode() != steer.Direct {
		t.Fatal("R7: steering off or not Direct")
	}
	q := in.steering().q
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	h := NewHandler(Options{Port: port, Token: goodToken, Ingest: in})
	var smu sync.Mutex
	var server, bigServer []time.Duration
	timed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		d := time.Since(start)
		if !strings.HasPrefix(r.URL.Path, HookPathPrefix) {
			return // note POSTs are not hooks
		}
		smu.Lock()
		server = append(server, d)
		if r.ContentLength > MaxHookBody/2 {
			bigServer = append(bigServer, d)
		}
		smu.Unlock()
	})
	srv := &http.Server{Handler: timed, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	hookURL := base + HookPathPrefix + "claude-code"
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: agents*2 + 8}, Timeout: 5 * time.Second}

	// Per-agent cycle: every observational fixture except session-end (a
	// session end expires every note and refuses notes until a start, which
	// would empty the queue), with the sub-agent's start first and every
	// SubagentStop fixture (subagent-stop*, workflow-subagent-stop*) last, so
	// its tool hooks run while it is live.
	type meta struct{ event, agent, session string }
	var names []string
	var stops []string
	for _, n := range fixtureNames(t) {
		switch {
		case n == "permission-request.json", n == "session-end.json", n == "subagent-start.json":
		case strings.Contains(n, "subagent-stop"):
			if !*steerLoadNoStop {
				stops = append(stops, n)
			}
		default:
			names = append(names, n)
		}
	}
	names = append(append([]string{"subagent-start.json"}, names...), stops...)
	agentName := func(a int) string { return fmt.Sprintf("agent%02d", a) }
	sessionName := func(a int) string { return fmt.Sprintf("load-%d", a%sessions) }
	bodies := make([][][]byte, agents)
	metas := make([][]meta, agents)
	rekey := func(name string, a int) ([]byte, meta) {
		var m map[string]any
		if err := json.Unmarshal(fixture(t, name), &m); err != nil {
			t.Fatal(err)
		}
		md := meta{event: m["hook_event_name"].(string), agent: event.MainAgentID, session: sessionName(a)}
		m["session_id"] = sessionName(a)
		if _, ok := m["agent_id"]; ok {
			m["agent_id"] = agentName(a)
			md.agent = agentName(a)
		}
		b, _ := json.Marshal(m)
		return b, md
	}
	for a := 0; a < agents; a++ {
		for _, n := range names {
			b, md := rekey(n, a)
			bodies[a] = append(bodies[a], b)
			metas[a] = append(metas[a], md)
		}
	}
	big := secretPayload(t, MaxHookBody)
	small := secretPayload(t, 4<<10)
	bigMeta := meta{event: "PostToolUse", agent: event.MainAgentID, session: "s-big"}

	postHook := func(body []byte) (int, []byte, time.Duration, error) {
		start := time.Now()
		res, err := client.Post(hookURL, "application/json", bytes.NewReader(body))
		d := time.Since(start)
		if err != nil {
			return 0, nil, d, err
		}
		b, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return res.StatusCode, b, d, nil
	}

	// Notes: attempted holds every text posted (text -> target), set before
	// the POST so a hook that takes the note first can still check it.
	var (
		attempted, created, delivered sync.Map
		seq                           atomic.Int64
		n201, n409, nOther            atomic.Int64
		otherMu                       sync.Mutex
		others                        []string
	)
	postNote := func(agent string) {
		text := fmt.Sprintf("Load note %d for %s: use the scratch database, not staging.", seq.Add(1), agent)
		attempted.Store(text, agent)
		b, _ := json.Marshal(map[string]string{"text": text})
		req, _ := http.NewRequest(http.MethodPost, base+"/v1/agents/"+agent+"/notes", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+goodToken)
		req.Header.Set("Content-Type", "application/json")
		res, err := client.Do(req)
		if err != nil {
			nOther.Add(1)
			otherMu.Lock()
			others = append(others, err.Error())
			otherMu.Unlock()
			return
		}
		rb, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		switch res.StatusCode {
		case http.StatusCreated:
			var out struct {
				NoteID string `json:"note_id"`
			}
			if json.Unmarshal(rb, &out) != nil || !event.ValidID(out.NoteID) {
				nOther.Add(1)
				return
			}
			created.Store(text, out.NoteID)
			n201.Add(1)
		case http.StatusConflict:
			n409.Add(1)
		default:
			nOther.Add(1)
			otherMu.Lock()
			others = append(others, fmt.Sprintf("%d %s", res.StatusCode, rb))
			otherMu.Unlock()
		}
	}

	// check validates one hook answer: {} or a note shape for the hook's own
	// event carrying an attempted note of the hook's own agent, once.
	var badMu sync.Mutex
	var badBodies []string
	var ctxDeliveries, blockDeliveries, bad atomic.Int64
	check := func(md meta, code int, body []byte) {
		fail := func(why string) {
			bad.Add(1)
			badMu.Lock()
			if len(badBodies) < 10 {
				badBodies = append(badBodies, fmt.Sprintf("%s (%s %s): %d %q", why, md.event, md.agent, code, body))
			}
			badMu.Unlock()
		}
		if code != http.StatusOK {
			fail("status")
			return
		}
		if string(body) == "{}" {
			return
		}
		if steeringForbidden.Match(body) {
			fail("forbidden field")
			return
		}
		var top map[string]json.RawMessage
		if err := json.Unmarshal(body, &top); err != nil {
			fail("not one JSON object")
			return
		}
		var text string
		switch {
		case len(top) == 1 && top["hookSpecificOutput"] != nil:
			var hso map[string]string
			if json.Unmarshal(top["hookSpecificOutput"], &hso) != nil || len(hso) != 2 ||
				hso["hookEventName"] != md.event || (md.event != "PreToolUse" && md.event != "PostToolUse") {
				fail("context shape")
				return
			}
			text = hso["additionalContext"]
			ctxDeliveries.Add(1)
		case len(top) == 2 && string(top["decision"]) == `"block"` && top["reason"] != nil:
			if md.event != "SubagentStop" || json.Unmarshal(top["reason"], &text) != nil {
				fail("block shape")
				return
			}
			blockDeliveries.Add(1)
		default:
			fail("not a contract shape")
			return
		}
		note, ok := strings.CutPrefix(text, steer.Envelope+"\n")
		if !ok {
			fail("envelope")
			return
		}
		target, ok := attempted.Load(note)
		if !ok || target.(string) != md.agent {
			fail("note not posted for this agent")
			return
		}
		if _, dup := delivered.LoadOrStore(note, md); dup {
			fail("delivered twice")
		}
	}

	// Setup: start the sessions and every sub-agent, wait until all are
	// running, then queue the initial notes.
	for s := 0; s < sessions; s++ {
		b, md := rekey("session-start.json", s)
		code, body, _, err := postHook(b)
		if err != nil {
			t.Fatal(err)
		}
		check(md, code, body)
	}
	for a := 0; a < agents; a++ {
		code, body, _, err := postHook(bodies[a][0]) // subagent-start
		if err != nil {
			t.Fatal(err)
		}
		check(metas[a][0], code, body)
	}
	deadline := time.Now().Add(10 * time.Second)
	for a := 0; a < agents; {
		s, ok := in.pipe.State(context.Background(), sessionName(a))
		if ok && s.Agents[agentName(a)] != nil && s.Agents[agentName(a)].Status == project.AgentRunning {
			a++
			continue
		}
		if time.Now().After(deadline) {
			t.Fatalf("agent %s never running", agentName(a))
		}
		time.Sleep(5 * time.Millisecond)
	}
	for a := 0; a < agents; a++ {
		for i := 0; i < initial; i++ {
			postNote(agentName(a))
		}
	}
	if got := q.Len(); got < agents*initial {
		t.Fatalf("queued %d notes before the load, want %d", got, agents*initial)
	}
	queuedAtStart := q.Len()

	// Samplers: Go resident peak (NFR-02, partial) and how many of the 50
	// sub-agents have a note queued (every 100 ms). The peak starts from what
	// is live (settleHeap, as the load tests of load_test.go do), not from
	// what the package's earlier tests freed but the runtime kept mapped.
	var peak atomic.Uint64
	baseline := settleHeap()
	var withNotesSum, withNotesN, withNotesMin, lenSum atomic.Int64
	withNotesMin.Store(agents)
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
			n := int64(0)
			for a := 0; a < agents; a++ {
				if len(q.Queued(sessionName(a), agentName(a))) > 0 {
					n++
				}
			}
			withNotesSum.Add(n)
			withNotesN.Add(1)
			lenSum.Add(int64(q.Len()))
			if n < withNotesMin.Load() {
				withNotesMin.Store(n)
			}
			select {
			case <-stopSampler:
				return
			case <-tick.C:
			}
		}
	}()

	var (
		mu        sync.Mutex
		samples   []time.Duration
		bigSample []time.Duration
		sent      atomic.Int64
	)
	end := time.Now().Add(*hookLoad)
	interval := time.Second * agents / rate // each agent posts every 250 ms
	var wg sync.WaitGroup
	// Top-up: one note every topEvery, round robin over the 50 sub-agents
	// and "main" (live in every session, so 409 agent_ambiguous).
	wg.Add(1)
	go func() {
		defer wg.Done()
		targets := make([]string, 0, agents+sessions)
		for a := 0; a < agents; a++ {
			targets = append(targets, agentName(a))
			if a%(agents/sessions) == 0 {
				targets = append(targets, event.MainAgentID)
			}
		}
		tick := time.NewTicker(topEvery)
		defer tick.Stop()
		for i := 0; time.Now().Before(end); i++ {
			<-tick.C
			postNote(targets[i%len(targets)])
		}
	}()
	for a := 0; a < agents; a++ {
		wg.Add(1)
		go func(a int) {
			defer wg.Done()
			tick := time.NewTicker(interval)
			defer tick.Stop()
			time.Sleep(time.Duration(a) * interval / agents) // spread the agents
			for i := 1; time.Now().Before(end); i++ {        // i = 0 (the start) was posted in setup
				<-tick.C
				k := i % len(bodies[a])
				body, md := bodies[a][k], metas[a][k]
				isBig := a == 0 && i%4 == 0 // one 1 MiB secret-bearing body per second
				if isBig {
					body, md = big, bigMeta
				} else if a == 1 && i%4 == 0 {
					body, md = small, bigMeta // one small secret-bearing body per second
				}
				code, b, d, err := postHook(body)
				sent.Add(1)
				if err != nil {
					bad.Add(1)
					continue
				}
				check(md, code, b)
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
	stopSampling()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	if err := in.Close(ctx); err != nil {
		t.Fatal(err)
	}
	stats := in.Pipeline().Stats()

	// Read the logs back (FR-11, SEC-11, SEC-06).
	st2, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	ms, err := st2.List()
	if err != nil {
		t.Fatal(err)
	}
	var logged, derived uint64
	kinds := map[event.Kind]int{}
	via := map[string]int{}
	queuedIDs := map[string]bool{}
	for _, m := range ms {
		last := ""
		err := st2.ReadAfterFunc(m.SessionID, "", func(e event.Event) error {
			if e.ID <= last {
				return fmt.Errorf("FR-11: session %s: id %s logged after %s", m.SessionID, e.ID, last)
			}
			last = e.ID
			logged++
			if strings.HasPrefix(e.RawRef, correlate.DerivedRefPrefix) {
				derived++
			}
			if strings.Contains(string(e.Payload), fakeSecret) {
				return fmt.Errorf("SEC-06: secret in the log: event %s", e.ID)
			}
			if strings.HasPrefix(string(e.Kind), "steer.") {
				kinds[e.Kind]++
				var p map[string]string
				_ = json.Unmarshal(e.Payload, &p)
				if e.Kind == event.KindSteerQueued {
					queuedIDs[p["note_id"]] = true
				}
				if e.Kind == event.KindSteerDelivered || e.Kind == event.KindSteerExpired {
					via[string(e.Kind)+" "+p["via"]]++
				}
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}

	all := append(append([]time.Duration(nil), samples...), bigSample...)
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	sort.Slice(bigSample, func(i, j int) bool { return bigSample[i] < bigSample[j] })
	sort.Slice(server, func(i, j int) bool { return server[i] < server[j] })
	sort.Slice(bigServer, func(i, j int) bool { return bigServer[i] < bigServer[j] })
	pct := func(s []time.Duration, p float64) time.Duration {
		if len(s) == 0 {
			return 0
		}
		return s[int(float64(len(s)-1)*p)]
	}
	avgWith := float64(withNotesSum.Load()) / float64(max(withNotesN.Load(), 1))
	avgLen := float64(lenSum.Load()) / float64(max(withNotesN.Load(), 1))
	t.Logf("NFR-01 steering load: %s, %d agents, %d hook requests (%d of 1 MiB), %.0f/s; p50 %s, p95 %s, p99 %s, max %s; 1 MiB p99 %s; "+
		"handler p50 %s, p99 %s, max %s; 1 MiB handler p99 %s; notes: %d queued at start, POST 201 %d, 409 %d, other %d; "+
		"sub-agents with a note queued: avg %.1f, min %d of %d; queue length avg %.1f; deliveries: context %d, block %d; "+
		"log: %v, via %v; accepted %d, dropped %d, appended %d, logged %d (derived %d), redacted %d; Go resident baseline %.1f MB, peak %.1f MB; strict %v",
		*hookLoad, agents, sent.Load(), len(bigSample), float64(sent.Load())/hookLoad.Seconds(),
		pct(all, .5), pct(all, .95), pct(all, .99), pct(all, 1), pct(bigSample, .99),
		pct(server, .5), pct(server, .99), pct(server, 1), pct(bigServer, .99),
		queuedAtStart, n201.Load(), n409.Load(), nOther.Load(), avgWith, withNotesMin.Load(), agents, avgLen,
		ctxDeliveries.Load(), blockDeliveries.Load(), kinds, via,
		stats.Accepted, stats.Dropped, stats.Appended, logged, derived, redacted.Load(), float64(baseline)/1e6, float64(peak.Load())/1e6, strictTiming())

	if bad.Load() != 0 {
		t.Errorf("NFR-05 / FR-6D / SEC-11: %d bad hook answers: %v", bad.Load(), badBodies)
	}
	if nOther.Load() != 0 {
		t.Errorf("note POSTs other than 201/409: %d: %v", nOther.Load(), others)
	}
	// A sub-agent reaches its stops after one 5.5 s cycle, so a block is
	// required only in a run longer than that.
	if ctxDeliveries.Load() == 0 || (*hookLoad >= 10*time.Second && len(stops) > 0 && blockDeliveries.Load() == 0) {
		t.Errorf("FR-68 / FR-69: deliveries context %d, block %d; want both", ctxDeliveries.Load(), blockDeliveries.Load())
	}
	// SEC-11: every 201 is a logged steer.queued; every delivered body a
	// logged steer.delivered; every delivered note was created (201).
	if int64(kinds[event.KindSteerQueued]) != n201.Load() {
		t.Errorf("SEC-11: steer.queued logged %d, 201 answers %d", kinds[event.KindSteerQueued], n201.Load())
	}
	if int64(kinds[event.KindSteerDelivered]) != ctxDeliveries.Load()+blockDeliveries.Load() {
		t.Errorf("SEC-11: steer.delivered logged %d, delivered bodies %d", kinds[event.KindSteerDelivered], ctxDeliveries.Load()+blockDeliveries.Load())
	}
	delivered.Range(func(k, _ any) bool {
		id, ok := created.Load(k)
		if !ok || !queuedIDs[id.(string)] {
			t.Errorf("SEC-11: delivered note %q was not created and logged", k)
		}
		return true
	})
	if logged-derived != stats.Accepted {
		t.Errorf("FR-11: %d events in the logs (%d derived), %d accepted", logged, derived, stats.Accepted)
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
		t.Errorf("NFR-02 (partial scale): Go resident peak %.1f MB, want < 150 MB", float64(peak.Load())/1e6)
	}
	if p99 := pct(server, .99); strictTiming() && p99 >= 20*time.Millisecond {
		t.Errorf("NFR-01: handler p99 %s, want < 20 ms", p99)
	}
	if p99 := pct(all, .99); strictTiming() && *hookLoad >= time.Minute && p99 >= 20*time.Millisecond {
		t.Errorf("NFR-01: round-trip p99 %s, want < 20 ms", p99)
	}
}
