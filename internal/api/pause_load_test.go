package api

import (
	"bytes"
	"context"
	"encoding/json"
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

// pauseMix is the hook mix of the paused-agent runs (add-soft-pause tasks
// 5.2 and 5.3). Per agent: the recorded 2.1.332 hooks re-keyed to its
// session (pauseMixSession) and id (pauseMixAgent), SubagentStart first,
// without PermissionRequest (held, not observational), SessionEnd, and the
// SubagentStop hooks (each would end the agent or the session, and with it
// the pause), plus the recorded 2.1.333 SubagentHandback PreToolUse last.
// want is each body's answer: the pause deny for a paused agent's own
// PreToolUse of any tool but SubagentHandback, {} for every other hook
// (FR-6C; no note is queued).
type pauseMix struct {
	bodies [][][]byte
	want   [][]string
	events [][]string // hook_event_name of each body
}

func pauseMixSession(a int) string { return fmt.Sprintf("pause-load-%d", a%4) }
func pauseMixAgent(a int) string   { return fmt.Sprintf("pagent%02d", a) }

// newPauseMix builds the mix of agents agents, the first paused of them
// paused.
func newPauseMix(t testing.TB, agents, paused int) pauseMix {
	t.Helper()
	raws := [][]byte{fixture(t, "subagent-start.json")}
	for _, n := range fixtureNames(t) {
		switch {
		case n == "subagent-start.json", n == "permission-request.json", n == "session-end.json", strings.Contains(n, "subagent-stop"):
		default:
			raws = append(raws, fixture(t, n))
		}
	}
	raws = append(raws, fixture(t, handback))
	m := pauseMix{bodies: make([][][]byte, agents), want: make([][]string, agents), events: make([][]string, agents)}
	for a := 0; a < agents; a++ {
		for _, raw := range raws {
			var p map[string]any
			if err := json.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			p["session_id"] = pauseMixSession(a)
			own := false
			if _, ok := p["agent_id"]; ok {
				p["agent_id"] = pauseMixAgent(a)
				own = true
			}
			b, err := json.Marshal(p)
			if err != nil {
				t.Fatal(err)
			}
			ev, _ := p["hook_event_name"].(string)
			tool, _ := p["tool_name"].(string)
			want := "{}"
			if a < paused && own && ev == "PreToolUse" && tool != "SubagentHandback" {
				want = pauseBody
			}
			m.bodies[a] = append(m.bodies[a], b)
			m.want[a] = append(m.want[a], want)
			m.events[a] = append(m.events[a], ev)
		}
	}
	return m
}

// startPauseMix starts the mix's sessions and agents through post, waits
// until every agent is running, pauses the first paused agents through put
// (PUT /v1/agents/{id}/pause?session=..., 204 each), and waits until the
// projection shows them paused.
func startPauseMix(t testing.TB, in *Ingest, m pauseMix, paused int, post func([]byte) (int, string), put func(string) int) {
	t.Helper()
	agents := len(m.bodies)
	for s := 0; s < min(agents, 4); s++ {
		var p map[string]any
		if err := json.Unmarshal(fixture(t, "session-start.json"), &p); err != nil {
			t.Fatal(err)
		}
		p["session_id"] = pauseMixSession(s)
		b, _ := json.Marshal(p)
		if code, body := post(b); code != http.StatusOK || body != "{}" {
			t.Fatalf("SessionStart of %s = %d %q", pauseMixSession(s), code, body)
		}
	}
	for a := 0; a < agents; a++ {
		if code, body := post(m.bodies[a][0]); code != http.StatusOK || body != "{}" {
			t.Fatalf("SubagentStart of %s = %d %q", pauseMixAgent(a), code, body)
		}
	}
	waitAll := func(what string, n int, ok func(*project.Agent) bool) {
		deadline := time.Now().Add(20 * time.Second)
		for a := 0; a < n; {
			st, found := in.pipe.State(context.Background(), pauseMixSession(a))
			if ag := st.Agents[pauseMixAgent(a)]; found && ag != nil && ok(ag) {
				a++
				continue
			}
			if time.Now().After(deadline) {
				t.Fatalf("agent %s never %s", pauseMixAgent(a), what)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	waitAll("running", agents, func(ag *project.Agent) bool { return ag.Status == project.AgentRunning })
	for a := 0; a < paused; a++ {
		if code := put("/v1/agents/" + pauseMixAgent(a) + "/pause?session=" + pauseMixSession(a)); code != http.StatusNoContent {
			t.Fatalf("PUT pause of %s = %d", pauseMixAgent(a), code)
		}
	}
	waitAll("paused", paused, func(ag *project.Agent) bool { return ag.Paused })
}

// checkPauseEvents checks the pause events of a mix run: exactly one
// agent.pause (reason user) per paused agent, and no agent.resume (no pause
// was lifted: the pauses outlast the run).
func checkPauseEvents(t testing.TB, logs map[string][]event.Event, paused int) {
	t.Helper()
	pauses := map[string]int{}
	for sid, evs := range logs {
		for _, e := range evs {
			switch e.Kind {
			case event.KindAgentPause:
				var p struct{ Reason string }
				if err := json.Unmarshal(e.Payload, &p); err != nil || p.Reason != steer.ReasonUser {
					t.Errorf("agent.pause %s/%s with payload %s, want reason %s", sid, e.Agent.ID, e.Payload, steer.ReasonUser)
				}
				pauses[sid+"/"+e.Agent.ID]++
			case event.KindAgentResume:
				t.Errorf("agent.resume %s/%s logged: no pause was lifted", sid, e.Agent.ID)
			}
		}
	}
	for a := 0; a < paused; a++ {
		if n := pauses[pauseMixSession(a)+"/"+pauseMixAgent(a)]; n != 1 {
			t.Errorf("%d agent.pause logged for %s, want 1", n, pauseMixAgent(a))
		}
	}
	if len(pauses) != paused {
		t.Errorf("agent.pause logged for %d agents, want %d", len(pauses), paused)
	}
}

// Task 5.3 and spec "Paused agents have tool calls denied" (FR-6C, NFR-05)
// across every recorded hook: with two of four agents paused, each agent
// sends its whole mix once. Every answer is 200 and exactly its expected
// body: the pause deny for a paused agent's own PreToolUse of any tool but
// SubagentHandback, {} for every other hook of a paused agent (PostToolUse,
// the hand-back, prompts, tasks, notifications, the turn's Stop) and for
// every hook of the others. This is the mix TestPauseHookLoad_NFR01 sends
// at 200 events/s, checked here at rest.
func TestPausedAgentsEveryHook_FR6C(t *testing.T) {
	const agents, paused = 4, 2
	s, _ := newPauseT(t, time.Hour)
	m := newPauseMix(t, agents, paused)
	post := func(b []byte) (int, string) { return http.StatusOK, s.raw(t, b) } // raw fails the test on any other status
	put := func(path string) int {
		code, _ := s.api(t, http.MethodPut, path, "", true)
		return code
	}
	startPauseMix(t, s.in, m, paused, post, put)
	denies, handbacks := 0, 0
	for a := 0; a < agents; a++ {
		last := len(m.bodies[a]) - 1
		for k := 1; k <= last; k++ {
			body := s.raw(t, m.bodies[a][k])
			if body != m.want[a][k] {
				t.Errorf("%s %s (body %d) = %q, want %q", pauseMixAgent(a), m.events[a][k], k, body, m.want[a][k])
			}
			if m.want[a][k] == pauseBody {
				denies++
			}
			if a < paused && k == last {
				handbacks++
			}
		}
	}
	if denies < 2*paused || handbacks != paused {
		t.Errorf("%d pause denies and %d paused hand-backs sent, want at least %d and %d", denies, handbacks, 2*paused, paused)
	}
	if n := s.in.steer.pauses.Len(); n != paused {
		t.Errorf("%d pauses held after the mix, want %d", n, paused)
	}
	checkPauseEvents(t, s.logs(t), paused)
}

// TestPauseHookLoad_NFR01 is add-soft-pause task 5.2: the NFR-01 load of
// TestHookLoad_NFR01 (200 events/s from 20 agents over a real loopback
// socket into the production handler, pipeline, and store) with
// interaction.steer on and 10 of the 20 agents paused for the whole run, so
// half the agents' PreToolUse hooks take the pause path and their
// SubagentHandback the exemption. The mix is pauseMix
// (TestPausedAgentsEveryHook_FR6C checks it at rest). Every answer must be
// 200 and exactly its expected body (NFR-05, FR-6C, FR-6D); every accepted
// event is logged once with ids increasing and nothing is dropped (FR-11);
// exactly one agent.pause (user) per paused agent and no agent.resume are
// logged; the handler p99 must be under 20 ms, and the round-trip p99 too
// in a run of a minute or more (strict mode only: no -race, CI unset; logged
// always, as in TestSteerHookLoad_NFR01); the Go resident peak must stay
// under 150 MB without -race (NFR-02, partial scale). The spec run:
//
//	go test -count=1 -v -run 'TestPauseHookLoad_NFR01$' ./internal/api -args -hook-load=60s
func TestPauseHookLoad_NFR01(t *testing.T) {
	if testing.Short() {
		t.Skip("load test skipped in -short mode")
	}
	const (
		agents = 20
		paused = 10
		rate   = 200 // hook events per second, all agents together
	)
	dir := t.TempDir()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Store.CaptureContent = true
	cfg.Interaction.Steer = true
	in, err := NewIngest(IngestOptions{Config: cfg, HashKey: testKey, Store: st})
	if err != nil {
		t.Fatal(err)
	}
	if in.steering() == nil {
		t.Fatal("interaction.steer is on, yet steering is off")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	h := NewHandler(Options{Port: port, Token: goodToken, Ingest: in})
	var smu sync.Mutex
	var server []time.Duration // handler time of the hooks, request read to response written
	timed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		d := time.Since(start)
		if !strings.HasPrefix(r.URL.Path, HookPathPrefix) {
			return // the pause PUTs are not hooks
		}
		smu.Lock()
		server = append(server, d)
		smu.Unlock()
	})
	srv := &http.Server{Handler: timed, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	hookURL := base + HookPathPrefix + "claude-code"
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: agents * 2}, Timeout: 5 * time.Second}

	m := newPauseMix(t, agents, paused)
	post := func(b []byte) (int, string) {
		res, err := client.Post(hookURL, "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		rb, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		return res.StatusCode, string(rb)
	}
	put := func(path string) int {
		req, _ := http.NewRequest(http.MethodPut, base+path, nil)
		req.Header.Set("Authorization", "Bearer "+goodToken)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	startPauseMix(t, in, m, paused, post, put)
	smu.Lock()
	server = server[:0] // the setup's hooks are not the load
	smu.Unlock()

	// NFR-02 where measurable: the Go resident peak while the load runs,
	// from what is live (settleHeap), as the load tests of load_test.go do.
	var peak atomic.Uint64
	baseline := settleHeap()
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

	var (
		mu                     sync.Mutex
		samples                []time.Duration
		bad, sent              atomic.Int64
		denies, handbacks      atomic.Int64
		badMu                  sync.Mutex
		badBodies              []string
		end                    = time.Now().Add(*hookLoad)
		interval               = time.Second * agents / rate // each agent posts every 100 ms
		wg                     sync.WaitGroup
		pausedSent, pausedDeny atomic.Int64
	)
	for a := 0; a < agents; a++ {
		wg.Add(1)
		go func(a int) {
			defer wg.Done()
			tick := time.NewTicker(interval)
			defer tick.Stop()
			time.Sleep(time.Duration(a) * interval / agents) // spread the agents
			last := len(m.bodies[a]) - 1                     // body 0, the start, was sent in setup
			for i := 0; time.Now().Before(end); i++ {
				<-tick.C
				k := 1 + i%last
				start := time.Now()
				res, err := client.Post(hookURL, "application/json", bytes.NewReader(m.bodies[a][k]))
				d := time.Since(start)
				sent.Add(1)
				if a < paused {
					pausedSent.Add(1)
				}
				if err != nil {
					bad.Add(1)
					continue
				}
				b, _ := io.ReadAll(res.Body)
				_ = res.Body.Close()
				if res.StatusCode != http.StatusOK || string(b) != m.want[a][k] {
					bad.Add(1)
					badMu.Lock()
					if len(badBodies) < 10 {
						badBodies = append(badBodies, fmt.Sprintf("%s %s: %d %q, want %q", pauseMixAgent(a), m.events[a][k], res.StatusCode, b, m.want[a][k]))
					}
					badMu.Unlock()
				}
				if m.want[a][k] == pauseBody {
					denies.Add(1)
					if string(b) == pauseBody {
						pausedDeny.Add(1)
					}
				}
				if a < paused && k == last {
					handbacks.Add(1)
				}
				mu.Lock()
				samples = append(samples, d)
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

	// The logs, read back (FR-11), and the pause events.
	st2, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	metas, err := st2.List()
	if err != nil {
		t.Fatal(err)
	}
	var logged, derived uint64
	pauseEvents := map[string][]event.Event{}
	for _, meta := range metas {
		last := ""
		err := st2.ReadAfterFunc(meta.SessionID, "", func(e event.Event) error {
			if e.ID <= last {
				return fmt.Errorf("FR-11: session %s: id %s logged after %s", meta.SessionID, e.ID, last)
			}
			last = e.ID
			logged++
			if strings.HasPrefix(e.RawRef, correlate.DerivedRefPrefix) {
				derived++
			}
			if e.Kind == event.KindAgentPause || e.Kind == event.KindAgentResume {
				pauseEvents[meta.SessionID] = append(pauseEvents[meta.SessionID], e)
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	}

	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	sort.Slice(server, func(i, j int) bool { return server[i] < server[j] })
	pct := func(s []time.Duration, p float64) time.Duration {
		if len(s) == 0 {
			return 0
		}
		return s[int(float64(len(s)-1)*p)]
	}
	t.Logf("NFR-01 paused load: %s, %d agents (%d paused), %d hook requests (%d from paused agents), %.0f/s; p50 %s, p95 %s, p99 %s, max %s; "+
		"handler p50 %s, p99 %s, max %s; pause denies %d of %d expected, paused hand-backs %d; accepted %d, dropped %d, appended %d, logged %d (derived %d); "+
		"Go resident baseline %.1f MB, peak %.1f MB; strict %v",
		*hookLoad, agents, paused, sent.Load(), pausedSent.Load(), float64(sent.Load())/hookLoad.Seconds(),
		pct(samples, .5), pct(samples, .95), pct(samples, .99), pct(samples, 1), pct(server, .5), pct(server, .99), pct(server, 1),
		pausedDeny.Load(), denies.Load(), handbacks.Load(), stats.Accepted, stats.Dropped, stats.Appended, logged, derived,
		float64(baseline)/1e6, float64(peak.Load())/1e6, strictTiming())

	if bad.Load() != 0 {
		t.Errorf("NFR-05 / FR-6C: %d answers were not 200 with the expected body: %v", bad.Load(), badBodies)
	}
	if denies.Load() == 0 || handbacks.Load() == 0 {
		t.Errorf("FR-6C: the load sent %d PreToolUse hooks to deny and %d paused hand-backs; want both", denies.Load(), handbacks.Load())
	}
	checkPauseEvents(t, pauseEvents, paused)
	if logged-derived != stats.Accepted {
		t.Errorf("FR-11: %d events in the logs (%d derived), %d accepted", logged, derived, stats.Accepted)
	}
	if stats.Dropped != 0 || stats.Appended != stats.Accepted+derived {
		t.Errorf("FR-11: accepted %d, appended %d (%d derived), dropped %d", stats.Accepted, stats.Appended, derived, stats.Dropped)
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
	if p99 := pct(samples, .99); strictTiming() && *hookLoad >= time.Minute && p99 >= 20*time.Millisecond {
		t.Errorf("NFR-01: round-trip p99 %s, want < 20 ms", p99)
	}
}
