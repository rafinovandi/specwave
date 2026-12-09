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
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/approval"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/enrich/correlate"
	"github.com/santekno/specwave/internal/enrich/stage"
	"github.com/santekno/specwave/internal/enrich/transcript"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/hub"
	"github.com/santekno/specwave/internal/store"
)

// hookLoad is the NFR-01 load duration. The spec scenario is 60 s:
//
//	go test -count=1 -v -run TestHookLoad_NFR01 ./internal/api -args -hook-load=60s
//
// The default keeps `go test ./...` short.
var hookLoad = flag.Duration("hook-load", 3*time.Second, "duration of the NFR-01 hook load test")

// strictTiming reports whether wall-clock bounds are asserted: only locally
// (CI unset) and without -race, as in internal/store.
func strictTiming() bool { return !raceEnabled && os.Getenv("CI") == "" }

// TestHookLoad_NFR01 is the NFR-01 / FR-12 load test: 200 events/s from 20
// simulated agents over a real loopback socket into the production handler,
// pipeline, and store, with recorded fixtures re-keyed per agent, one
// secret-bearing 1 MiB payload per second in the mix, and one secret-bearing
// 4 KiB payload per second. The 1 MiB bodies' content is over the adapter's
// 64 KiB cap, so the adapter replaces it with K_hash and K_len before the
// redactor sees it (they load the handler and the store, not masking); the
// 4 KiB bodies keep their content with capture on and are what the real
// redactor (redactorFor, add-secret-redaction) masks. Every response must be 2xx
// with {} and every accepted event must be in its session's log once, ids
// increasing (read back from the files); p99 must be under 20 ms (asserted
// in strict mode, logged otherwise; see the end of the test for which p99).
// The 1 MiB bodies are half a percent of the requests, so the mix's p99 does
// not see them; their own round trip and handler time are logged only.
//
// Like serve, the ingest runs the stage detector (hermetic: loadStage), so
// every hook also passes through skill and Bash detection, and the stage
// events it derives are logged beside the hook events (add-stage-detection
// follow-up, ADR-045).
func TestHookLoad_NFR01(t *testing.T) { runHookLoad(t, loadMode{}) }

// TestHookLoadMeter_NFR01 is TestHookLoad_NFR01 with the context meter on,
// as serve runs it (IngestOptions.Transcripts): every session and
// sub-agent transcript the fixtures name exists under the transcript root
// and grows every 100 ms, so the tailer reads, emits usage.tokens, and
// submits them into the same queue while the hooks are under load. The
// same bounds hold, every usage.tokens is in the logs, none reports a zero
// reading, and every reading names its agent's model, none an unavailable
// one (NFR-01, NFR-05, FR-11, FR-30, FR-50, FR-52; checkLoadReadingModels).
// Run the spec length with -run 'TestHookLoadMeter_NFR01$' -args -hook-load=60s.
func TestHookLoadMeter_NFR01(t *testing.T) { runHookLoad(t, loadMode{meter: true}) }

// TestHookLoadDuringReconcile_NFR01 is add-openspec-reconciler task 4.2 and
// its spec scenario "CLI slow during a burst" (NFR-01, NFR-05): the load of
// TestHookLoad_NFR01, less SessionEnd (see runHookLoad), while each
// session's OpenSpec poller runs cycles against a slow CLI (0.6 s per JSON
// command) through the production ExecRunner, so real processes start, are
// read, and are waited on during the load. The detector's stage requests
// feed the pollers as in serve. Every response must still be 200 {} with
// nothing dropped, the pollers' change.sync events reach the logs like hook
// events, and the p99 bounds are those of TestHookLoad_NFR01 (strict mode
// only). The spec run:
//
//	go test -count=1 -v -run TestHookLoadDuringReconcile_NFR01 ./internal/api -args -hook-load=60s
func TestHookLoadDuringReconcile_NFR01(t *testing.T) { runHookLoad(t, loadMode{reconcile: true}) }

// TestHookLoadApproval_NFR01 is TestHookLoad_NFR01 with the approval broker
// composed as serve composes it (add-approval-broker task 6.3, FR-61): no
// dashboard viewer is connected, and every agent's mix also holds the
// recorded PermissionRequest, which must be answered at once with 200 and
// an empty body and logged as one approval.request and one approval.decision
// released by no_viewer. The NFR-01 bounds apply to the whole mix; the
// PermissionRequest round trips are also logged on their own. Run the spec
// length with -run 'TestHookLoadApproval_NFR01$' -args -hook-load=60s.
func TestHookLoadApproval_NFR01(t *testing.T) { runHookLoad(t, loadMode{approvals: true}) }

// permissionEvent marks a PermissionRequest body as loadBodiesWith encodes it.
var permissionEvent = []byte(`"hook_event_name":"PermissionRequest"`)

// loadMode selects what runs beside the hook load. The stage detector always
// runs.
type loadMode struct {
	meter     bool // the context meter, with growing transcripts
	reconcile bool // OpenSpec pollers against a slow fake CLI
	approvals bool // the approval broker on, PermissionRequest in the mix (TestHookLoadApproval_NFR01)
	adopt     bool // meter on, no SessionStart: orchestrator tails adopted from notes (TestHookLoadAdopt_NFR01)
}

// loadStage is the stage detector of the load runs: the production detector
// with the file system reduced to two scratch directories, so no run reads
// the developer's home or the repository's skills. The home holds the
// OpenSpec 2.x skill directories, so session.start discovery does real
// (small) directory listings beside the load.
func loadStage(t *testing.T, project string) *stage.Detector {
	t.Helper()
	home := t.TempDir()
	for _, n := range []string{"openspec-explore", "openspec-propose", "openspec-apply-change", "openspec-verify-change", "openspec-archive-change"} {
		if err := os.MkdirAll(filepath.Join(home, ".claude", "skills", n), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return stage.New(stage.Options{Home: home, ProjectDirs: []string{project}})
}

func runHookLoad(t *testing.T, mode loadMode) {
	meter := mode.meter || mode.adopt
	if testing.Short() {
		t.Skip("load test skipped in -short mode")
	}
	const (
		agents = 20
		rate   = 200 // events per second, all agents together
	)
	dir := t.TempDir()
	st, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	var skip []string // permission-request.json is in the mix only with mode.approvals
	if mode.reconcile {
		// A session ends once. Replayed every 2.3 s per session, SessionEnd
		// would stop that session's poller each time, mid-cycle, so no
		// reconciliation would stay running, which is the scenario's premise.
		skip = append(skip, "session-end.json")
	}
	bodies := loadBodiesWith(t, agents, mode.approvals, skip...)
	if mode.adopt {
		bodies = adoptMix(t, bodies) // no SessionStart; prompt and turn-end hooks between the others
	}
	var transcripts map[string]transcript.Format
	stopAppend := func() {}
	if meter {
		home := t.TempDir()
		transcripts = TranscriptFormats(home, func(string) string { return "" })
		files := meterTranscripts(t, claudecode.TranscriptRoot(home, ""), bodies)
		if mode.adopt {
			stopAppend = growAdoptTranscripts(t, files)
		} else {
			stopAppend = growTranscripts(t, files)
		}
		defer stopAppend()
	}
	cfg := config.Default()
	cfg.Store.CaptureContent = true
	var redacted atomic.Int64
	project := t.TempDir()
	opts := IngestOptions{Config: cfg, HashKey: testKey, Store: st, Transcripts: transcripts,
		redact: countingRedactor(redactorFor(testKey), &redacted)}
	var cli *slowCLI
	if mode.reconcile {
		cli = newSlowCLI(t)
		project = cli.project
		opts.OpenSpec = cli.options()
	}
	opts.Stage = loadStage(t, project)
	in, err := NewIngest(opts)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	hopts := Options{Port: port, Ingest: in}
	if mode.approvals {
		// serve's broker: the validated default window, viewers from a hub
		// no client ever joins, decisions recorded into the pipeline.
		hopts.Approvals = approval.New(approval.Options{
			Hold: time.Duration(config.Default().Approval.HoldSeconds) * time.Second, Viewers: hub.New(hub.Options{}), Emit: in.Pipeline().Submit,
		})
	}
	h := NewHandler(hopts)
	var smu sync.Mutex
	var server []time.Duration    // handler time, request read to response written
	var bigServer []time.Duration // the same, 1 MiB bodies only (logged, see the end)
	timed := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		h.ServeHTTP(w, r)
		d := time.Since(start)
		smu.Lock()
		server = append(server, d)
		if r.ContentLength > MaxHookBody/2 {
			bigServer = append(bigServer, d)
		}
		smu.Unlock()
	})
	srv := &http.Server{Handler: timed, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/v1/hooks/claude-code"

	big := secretPayload(t, MaxHookBody)
	small := secretPayload(t, 4<<10) // kept with capture on, so the secret reaches the redactor
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: agents * 2}, Timeout: 5 * time.Second}

	var (
		mu         sync.Mutex
		samples    []time.Duration
		bigSample  []time.Duration
		permSample []time.Duration // PermissionRequest round trips (also in samples)
		bad        atomic.Int64
		sent       atomic.Int64
	)
	// NFR-02 where measurable (stage 3): the peak of the Go runtime's resident
	// estimate while the load runs. Partial scale only: 20 agents and 12,000
	// events here, not 50 agents, 100k events per session, and 10 SSE clients.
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

	deadline := time.Now().Add(*hookLoad)
	interval := time.Second * agents / rate // each agent posts every 100 ms
	var wg sync.WaitGroup
	for a := 0; a < agents; a++ {
		wg.Add(1)
		go func(a int) {
			defer wg.Done()
			tick := time.NewTicker(interval)
			defer tick.Stop()
			time.Sleep(time.Duration(a) * interval / agents) // spread the agents
			for i := 0; time.Now().Before(deadline); i++ {
				<-tick.C
				body := bodies[a][i%len(bodies[a])]
				isBig := a == 0 && i%10 == 0 // one 1 MiB secret-bearing body per second
				if isBig {
					body = big
				} else if a == 1 && i%10 == 0 {
					body = small // one small secret-bearing body per second
				}
				// With no viewer a PermissionRequest is answered with an
				// empty body (FR-61, SEC-07); every other hook with {}.
				perm := mode.approvals && bytes.Contains(body, permissionEvent)
				want := "{}"
				if perm {
					want = ""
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
				if res.StatusCode != http.StatusOK || string(b) != want {
					bad.Add(1)
				}
				mu.Lock()
				if isBig {
					bigSample = append(bigSample, d)
				} else {
					samples = append(samples, d)
				}
				if perm {
					permSample = append(permSample, d)
				}
				mu.Unlock()
			}
		}(a)
	}
	wg.Wait()
	meterStats, _ := in.MeterStats()
	stopAppend()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = srv.Shutdown(ctx)
	if err := in.Close(ctx); err != nil {
		t.Fatal(err)
	}
	stopSampling()

	stats := in.Pipeline().Stats()

	// FR-11 (stage 3): every accepted event is in its session's log exactly
	// once, with ids increasing in log order (the id-order rule under
	// concurrent posts), and the secret never reached any log (SEC-06). The
	// logs are read back, so a counter cannot stand in for the file.
	st2, err := store.Open(store.Options{Dir: dir, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	metas, err := st2.List()
	if err != nil {
		t.Fatal(err)
	}
	// derived counts the events the parent correlator (msg.*, spawn_unmatched
	// notes) and the stage detector (stage.* and skill notes, which carry
	// the id of their trigger) added; they are logged but were never
	// submitted. usage.tokens events come from the context meter, and
	// change.sync events from the pollers, which submit them like hook
	// events, so they count as accepted.
	var logged, derived, stageDerived, usage, unavailable, zero uint64
	var approvalRequests, approvalReleased uint64 // approval events (mode.approvals)
	syncs := map[string]int{}                     // change.sync events per session (reconcile run)
	var sessionStarts uint64                      // session.start events (none in the adopt run)
	var fileEvents uint64                         // tool events naming the file they wrote (fileToolBodies)
	mainReadings := map[string]int{}              // the orchestrator's readings with numbers, per session
	readingModels := map[string]int{}             // readings with numbers by "<main|sub-agent> <agent.model>"
	for _, m := range metas {
		last := ""
		err := st2.ReadAfterFunc(m.SessionID, "", func(e event.Event) error {
			if e.ID <= last {
				return fmt.Errorf("FR-11: session %s: id %s logged after %s", m.SessionID, e.ID, last)
			}
			last = e.ID
			logged++
			if strings.HasPrefix(e.RawRef, correlate.DerivedRefPrefix) {
				derived++
			} else if stageDerivedEvent(e) {
				derived++
				stageDerived++
			}
			if e.Kind == event.KindChangeSync {
				syncs[m.SessionID]++
			}
			if strings.Contains(string(e.Payload), fakeSecret) {
				return fmt.Errorf("SEC-06: secret in the log: event %s", e.ID)
			}
			switch e.Kind {
			case event.KindApprovalRequest:
				approvalRequests++
			case event.KindApprovalDecision:
				var p struct{ Outcome, By string }
				if err := json.Unmarshal(e.Payload, &p); err != nil || p.Outcome != string(approval.OutcomeReleased) || p.By != approval.ByNoViewer {
					return fmt.Errorf("SEC-07: approval.decision %s with no viewer: %s, want released by no_viewer", e.ID, e.Payload)
				}
				approvalReleased++
			}
			if e.Kind == event.KindSessionStart {
				sessionStarts++
			}
			if (e.Kind == event.KindToolPre || e.Kind == event.KindToolPost || e.Kind == event.KindToolFail) && fileKeyed(e.Payload) {
				fileEvents++
			}
			if e.Kind == event.KindUsageTokens {
				usage++
				var p map[string]json.RawMessage
				if err := json.Unmarshal(e.Payload, &p); err != nil {
					return fmt.Errorf("usage.tokens %s: %w", e.ID, err)
				}
				switch n := string(p["peak_context_tokens"]); {
				case string(p["unavailable"]) == "true":
					unavailable++
					// show-agent-models D1: an unavailable reading names no model.
					if e.Agent.Model != "" {
						return fmt.Errorf("FR-30: unavailable usage.tokens %s names model %q", e.ID, e.Agent.Model)
					}
				case n == "" || n == "0":
					zero++
				default:
					who := "sub-agent"
					if e.Agent.ID == event.MainAgentID {
						who = event.MainAgentID
						mainReadings[m.SessionID]++
					}
					readingModels[who+" "+e.Agent.Model]++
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
	t.Logf("NFR-01 load: %s, %d agents, %d requests (%d of 1 MiB), %.0f/s; p50 %s, p95 %s, p99 %s, max %s; 1 MiB p99 %s; handler p50 %s, p99 %s, max %s; "+
		"1 MiB handler p99 %s, max %s; accepted %d, dropped %d, appended %d, logged %d (derived %d, of which by the stage detector %d), redacted %d; "+
		"meter %v: usage.tokens logged %d (unavailable %d, zero %d), tails %d, emitted %d, dropped ops %d; Go resident baseline %.1f MB, peak %.1f MB; strict %v",
		*hookLoad, agents, sent.Load(), len(bigSample), float64(sent.Load())/hookLoad.Seconds(),
		pct(all, .5), pct(all, .95), pct(all, .99), pct(all, 1), pct(bigSample, .99), pct(server, .5), pct(server, .99), pct(server, 1),
		pct(bigServer, .99), pct(bigServer, 1), stats.Accepted, stats.Dropped, stats.Appended, logged, derived, stageDerived, redacted.Load(),
		meter, usage, unavailable, zero, meterStats.Tails, meterStats.Emitted, meterStats.DroppedOps,
		float64(baseline)/1e6, float64(peak.Load())/1e6, strictTiming())

	if stageDerived == 0 {
		t.Error("the stage detector derived no event during the load: the hooks named no OpenSpec skill or command")
	}
	// crew-card-liveliness task 8.2 (FR-30, ADR-077): the Edit, Write, and
	// NotebookEdit hooks went through the adapter's file key under the load;
	// the secret in the Write path is masked like any content (the SEC-06
	// check above found no fakeSecret in any log).
	t.Logf("file-writing tool events logged with file: %d", fileEvents)
	if fileEvents == 0 {
		t.Error("FR-30: no logged tool event names a file: the file-writing hooks never reached the adapter under the load")
	}
	if mode.approvals {
		sort.Slice(permSample, func(i, j int) bool { return permSample[i] < permSample[j] })
		t.Logf("PermissionRequest with no viewer: %d round trips, p50 %s, p99 %s, max %s; logged %d approval.request, %d released by no_viewer",
			len(permSample), pct(permSample, .5), pct(permSample, .99), pct(permSample, 1), approvalRequests, approvalReleased)
		if len(permSample) == 0 || approvalRequests != uint64(len(permSample)) || approvalReleased != approvalRequests {
			t.Errorf("FR-61: %d PermissionRequests answered, %d approval.request and %d released by no_viewer logged; want all equal and > 0",
				len(permSample), approvalRequests, approvalReleased)
		}
	} else if approvalRequests != 0 || approvalReleased != 0 {
		t.Errorf("no PermissionRequest in the mix, yet %d approval.request and %d approval.decision logged", approvalRequests, approvalReleased)
	}
	if logged-derived != stats.Accepted {
		t.Errorf("FR-11: %d events in the logs (%d derived by the correlator and the stage detector), %d accepted", logged, derived, stats.Accepted)
	}
	switch {
	case !meter && usage != 0:
		t.Errorf("meter off: %d usage.tokens logged", usage)
	case meter && (usage == 0 || usage == unavailable):
		t.Errorf("FR-50: meter on: usage.tokens logged %d, of which unavailable %d; want readings", usage, unavailable)
	case meter && zero != 0:
		t.Errorf("FR-52: %d usage.tokens report a zero reading", zero)
	}
	if meter {
		checkLoadReadingModels(t, mode, readingModels, mainReadings, sessionStarts)
	}
	// Asserted without -race only, as internal/store does for its NFR-02 RSS
	// bound; logged always.
	if !raceEnabled && peak.Load() >= nfr02RSSBytes {
		t.Errorf("NFR-02 (partial scale): Go resident peak %.1f MB, want < 150 MB", float64(peak.Load())/1e6)
	}

	if redacted.Load() == 0 {
		t.Error("no secret-bearing event was masked by the redactor")
	}
	if stats.RedactionFailed != 0 {
		t.Errorf("SEC-06: %d redaction failures", stats.RedactionFailed)
	}
	if bad.Load() != 0 {
		t.Errorf("NFR-05: %d responses were not 200 {} (or 200 with an empty body for a PermissionRequest)", bad.Load())
	}
	if stats.Dropped != 0 || stats.Appended != stats.Accepted+derived {
		t.Errorf("FR-11: accepted %d, appended %d (%d derived), dropped %d", stats.Accepted, stats.Appended, derived, stats.Dropped)
	}
	if got := float64(sent.Load()) / hookLoad.Seconds(); got < rate*0.8 {
		t.Errorf("offered rate %.0f/s, want about %d/s", got, rate)
	}
	// The reconcile run must have reconciled during the load, or it proves
	// nothing: every session's poller ran the CLI, and change.sync events
	// went through the pipeline into the logs (counted in FR-11 above).
	if cli != nil {
		runs := cli.runs(t)
		total := 0
		for _, n := range syncs {
			total += n
		}
		t.Logf("reconciliation during the load: %d --version, %d status, %d list CLI runs; %d change.sync events in %d of %d sessions",
			runs["--version"], runs["status"], runs["list"], total, len(syncs), len(metas))
		if runs["status"] < 4 {
			t.Errorf("FR-22: %d `openspec status` runs during the load, want at least one per session (4)", runs["status"])
		}
		if total == 0 {
			t.Error("FR-22: no change.sync reached a log during the load")
		}
	}
	// The handler's own time is asserted in every strict run. The client-side
	// round trip, which also measures how the host schedules 20 client
	// goroutines, is asserted for an explicit run of at least 60 s (the spec
	// scenario); the short default run beside other packages only logs it.
	if p99 := pct(server, .99); strictTiming() && p99 >= 20*time.Millisecond {
		t.Errorf("NFR-01: handler p99 %s, want < 20 ms", p99)
	}
	if p99 := pct(all, .99); strictTiming() && *hookLoad >= time.Minute && p99 >= 20*time.Millisecond {
		t.Errorf("NFR-01: round-trip p99 %s, want < 20 ms", p99)
	}
}

// meterTranscripts points every transcript path in bodies at a file under
// root (the orchestrator's per session, each sub-agent's at the path the
// adapter derives) and returns those files.
func meterTranscripts(t *testing.T, root string, bodies [][][]byte) []string {
	t.Helper()
	proj := filepath.Join(root, "-workspace-project")
	files := map[string]bool{}
	for a := range bodies {
		for i, b := range bodies[a] {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			sess, _ := m["session_id"].(string)
			if _, ok := m["transcript_path"]; ok {
				m["transcript_path"] = filepath.Join(proj, sess+".jsonl")
				files[filepath.Join(proj, sess+".jsonl")] = true
			}
			if id, ok := m["agent_id"].(string); ok {
				p := filepath.Join(proj, sess, "subagents", "agent-"+id+".jsonl")
				files[p] = true
				if _, ok := m["agent_transcript_path"]; ok {
					m["agent_transcript_path"] = p
				}
			}
			out, err := json.Marshal(m)
			if err != nil {
				t.Fatal(err)
			}
			bodies[a][i] = out
		}
	}
	paths := make([]string, 0, len(files))
	for p := range files {
		copyFixture(t, "subagent.jsonl", p)
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

// growTranscripts appends one usage record with a larger context to every
// file each 100 ms until the returned stop is called (idempotent).
func growTranscripts(t *testing.T, files []string) (stop func()) {
	t.Helper()
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for n := int64(80_000); ; n += 10 {
			select {
			case <-quit:
				return
			case <-tick.C:
			}
			line := fmt.Sprintf(`{"type":"assistant","isSidechain":true,"message":{"id":"msg_load_%d","model":"claude-opus-4-5-20251101",`+
				`"usage":{"input_tokens":%d,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}}}`+"\n", n, n)
			for _, p := range files {
				f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o600)
				if err != nil {
					continue
				}
				_, _ = f.WriteString(line)
				_ = f.Close()
			}
		}
	}()
	return sync.OnceFunc(func() { close(quit); <-done })
}

// stageDerivedEvent reports whether e is one the stage detector derived: a
// stage event or a skill note, each of which names its trigger.
func stageDerivedEvent(e event.Event) bool {
	switch e.Kind {
	case event.KindStageEnter, event.KindStageExit, event.KindNote:
	default:
		return false
	}
	var p struct {
		TriggerID string `json:"trigger_id"`
	}
	return json.Unmarshal(e.Payload, &p) == nil && p.TriggerID != ""
}

// openspecBodies are the two hooks the stage detector acts on, made from
// recorded fixtures (no recorded hook names an OpenSpec skill or command):
// the expansion of the apply skill for add-auth, and an `openspec validate
// add-auth` Bash call. Each derives stage events and, in the reconcile run,
// asks the poller for a cycle.
func openspecBodies(t *testing.T) []map[string]any {
	t.Helper()
	read := func(name string) map[string]any {
		var m map[string]any
		if err := json.Unmarshal(fixture(t, name), &m); err != nil {
			t.Fatal(err)
		}
		return m
	}
	expansion := read("user-prompt-expansion.json")
	expansion["command_name"], expansion["command_args"], expansion["prompt"] = "openspec-apply-change", "add-auth", "/openspec-apply-change add-auth"
	bash := read("post-tool-use-bash-subagent.json")
	in, ok := bash["tool_input"].(map[string]any)
	if !ok {
		t.Fatal("post-tool-use-bash-subagent.json has no tool_input object")
	}
	in["command"] = "openspec validate add-auth"
	return []map[string]any{expansion, bash}
}

// worktreeBodies are the payloads recorded on 2.1.334, sorted by file name.
func worktreeBodies(t *testing.T) []map[string]any {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(fixtures334, "*.json"))
	if err != nil || len(names) == 0 {
		t.Fatalf("2.1.334 fixtures: %v (%d)", err, len(names))
	}
	sort.Strings(names)
	out := make([]map[string]any, 0, len(names))
	for _, name := range names {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out = append(out, m)
	}
	return out
}

// fileToolBodies are the file-writing tool hooks of the NFR-01 mix
// (crew-card-liveliness task 8.2; FR-30, ADR-077, SEC-06), made from the
// recorded Bash hooks with the tool name and input replaced, since no
// recorded fixture writes a file: an Edit before and after, a Write before
// and after whose path holds fakeSecret (so the redactor must mask the
// content key file under load), a failed Write, and a NotebookEdit after.
func fileToolBodies(t *testing.T) []map[string]any {
	t.Helper()
	secretPath := "/workspace/project/config/" + fakeSecret + ".env"
	edit := map[string]any{"file_path": "/workspace/project/src/app.ts", "old_string": "light", "new_string": "dark", "replace_all": false}
	write := map[string]any{"file_path": secretPath, "content": "THEME=dark\n"}
	var out []map[string]any
	add := func(b []byte) {
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	add(fileToolHook(t, "PreToolUse", "Edit", edit))
	add(fileToolHook(t, "PostToolUse", "Edit", edit))
	add(fileToolHook(t, "PreToolUse", "Write", write))
	add(fileToolHook(t, "PostToolUse", "Write", write))
	var fail map[string]any
	if err := json.Unmarshal(fixture(t, "post-tool-use-failure.json"), &fail); err != nil {
		t.Fatal(err)
	}
	fail["tool_name"], fail["tool_input"] = "Write", map[string]any{"file_path": "/workspace/project/locked.txt", "content": "x"}
	fail["error"] = "EACCES: permission denied, open '/workspace/project/locked.txt'"
	b, err := json.Marshal(fail)
	if err != nil {
		t.Fatal(err)
	}
	add(b)
	add(fileToolHook(t, "PostToolUse", "NotebookEdit", map[string]any{"notebook_path": "/workspace/project/analysis.ipynb", "new_source": "print(1)"}))
	return out
}

// fileKeyed reports whether a logged tool event names the file it wrote:
// payload file with capture on, file_hash with capture off.
func fileKeyed(raw json.RawMessage) bool {
	var p map[string]json.RawMessage
	if json.Unmarshal(raw, &p) != nil {
		return false
	}
	_, file := p["file"]
	_, hash := p["file_hash"]
	return file || hash
}

// TestLoadBodiesIncludeFileWrites_NFR01: every agent's mix holds the Edit,
// Write, and NotebookEdit hooks early enough for a 3 s run (30 posts per
// agent) to send them (crew-card-liveliness task 8.2).
func TestLoadBodiesIncludeFileWrites_NFR01(t *testing.T) {
	const agents, reach = 20, 30
	for a, list := range loadBodiesWith(t, agents, false) {
		seen := map[string]bool{}
		for _, b := range list[:min(reach, len(list))] {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			ev, _ := m["hook_event_name"].(string)
			tool, _ := m["tool_name"].(string)
			seen[ev+" "+tool] = true
		}
		for _, k := range []string{"PreToolUse Edit", "PostToolUse Edit", "PreToolUse Write", "PostToolUse Write", "PostToolUseFailure Write", "PostToolUse NotebookEdit"} {
			if !seen[k] {
				t.Errorf("agent %d: no %s hook in the first %d bodies", a, k, reach)
			}
		}
	}
}

// TestLoadBodiesIncludeWorktreeShapes: the NFR-01 mix posts the 2.1.334
// worktree shapes (a WorktreeCreate and a WorktreeRemove payload, a tool
// event whose cwd is a worktree) to every agent, early enough in its list
// for a 3 s run (30 posts per agent) to send them.
func TestLoadBodiesIncludeWorktreeShapes(t *testing.T) {
	const agents, reach = 20, 30
	bodies := loadBodiesWith(t, agents, false)
	for a, list := range bodies {
		seen := map[string]bool{}
		for _, b := range list[:min(reach, len(list))] {
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			ev, _ := m["hook_event_name"].(string)
			cwd, _ := m["cwd"].(string)
			seen[ev] = true
			if ev == "PreToolUse" && strings.Contains(cwd, "/.claude/worktrees/") {
				seen["worktree cwd"] = true
			}
		}
		for _, k := range []string{"WorktreeCreate", "WorktreeRemove", "worktree cwd"} {
			if !seen[k] {
				t.Errorf("agent %d: no %s in the first %d bodies", a, k, reach)
			}
		}
	}
}

// loadBodies gives each agent the recorded fixtures except the skip names
// and the PermissionRequest, with its own session (4 sessions) and agent id.
func loadBodies(t *testing.T, agents int, skip ...string) [][][]byte {
	t.Helper()
	return loadBodiesWith(t, agents, false, skip...)
}

// loadBodiesWith is loadBodies, plus the recorded PermissionRequest when
// permission is set (held with a viewer; answered at once without one).
func loadBodiesWith(t *testing.T, agents int, permission bool, skip ...string) [][][]byte {
	t.Helper()
	// The OpenSpec hooks come first: an agent posts every body of its list
	// in turn but a short run (3 s is 30 posts) does not get through a list
	// that grows with the recorded fixtures (the workflow-* spike added
	// ten), so bodies at the end would never be sent.
	base := openspecBodies(t)
	// The payloads recorded on 2.1.334 (add-worktree-labels, FR-75) come
	// next, for the same reason: worktree cwd values on tool, spawn and stop
	// events, and the WorktreeCreate and WorktreeRemove payloads that stay
	// unknown_event notes (ADR-030, FR-13), are in every run's mix.
	base = append(base, worktreeBodies(t)...)
	// The file-writing tool hooks (crew-card-liveliness, FR-30, ADR-077) come
	// next, for the same reason: the adapter's file key runs on the hook path
	// in every NFR-01 run.
	base = append(base, fileToolBodies(t)...)
	for _, name := range fixtureNames(t) {
		if (name == "permission-request.json" && !permission) || slices.Contains(skip, name) {
			continue // a PermissionRequest is held, not observational
		}
		var m map[string]any
		if err := json.Unmarshal(fixture(t, name), &m); err != nil {
			t.Fatal(err)
		}
		base = append(base, m)
	}
	out := make([][][]byte, agents)
	for a := range out {
		for _, m := range base {
			c := map[string]any{}
			for k, v := range m {
				c[k] = v
			}
			c["session_id"] = fmt.Sprintf("load-%d", a%4)
			if _, ok := c["agent_id"]; ok {
				c["agent_id"] = fmt.Sprintf("agent%02d", a)
			}
			b, _ := json.Marshal(c)
			out[a] = append(out[a], b)
		}
	}
	return out
}

// nfr02RSSBytes is the NFR-02 memory bound, RSS < 150 MB.
const nfr02RSSBytes = 150_000_000

// goResident is the Go runtime's resident estimate: all memory it has mapped
// minus heap memory released to the OS. Process RSS adds the binary's pages
// and non-Go mappings. Zero when the runtime does not report the metrics.
func goResident() uint64 {
	s := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 || s[1].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return s[0].Value.Uint64() - s[1].Value.Uint64()
}

// settleHeap collects garbage and returns freed heap to the OS, so that a
// load test's goResident peak starts from what is live, not from what the
// package's earlier tests allocated and freed but the runtime had not yet
// scavenged (CI measured 209 to 227 MB in a full package run against about
// 31 MB for the test alone; the server process runs only its own load). It
// returns goResident after settling, the baseline the test logs.
func settleHeap() uint64 {
	runtime.GC()
	debug.FreeOSMemory()
	return goResident()
}

// countingRedactor wraps the real redaction stage and counts the
// secret-bearing events it masked (fakeSecret in, not out), so the test can
// show the secret path was exercised.
func countingRedactor(rf func(event.Event) (event.Event, bool), n *atomic.Int64) func(event.Event) (event.Event, bool) {
	return func(e event.Event) (event.Event, bool) {
		out, failed := rf(e)
		if bytes.Contains(e.Payload, []byte(fakeSecret)) && !bytes.Contains(out.Payload, []byte(fakeSecret)) {
			n.Add(1)
		}
		return out, failed
	}
}

// slowCLI is the fake `openspec` of TestHookLoadDuringReconcile_NFR01: a
// POSIX shell script alone on PATH, which the production ExecRunner starts as
// a real process (no test needs a global openspec). Each run appends its
// first argument to calls.log, then answers from the recorded 2.2.0 output
// after a delay: 0.1 s for --version, 0.6 s for status and list. list reports
// one of eight task counts for add-auth, picked by the script's pid, so most
// cycles change the CLI view and emit a change.sync.
type slowCLI struct {
	dir     string // the script, its data, and calls.log
	project string // the served project directory, where the CLI runs
}

func newSlowCLI(t *testing.T) *slowCLI {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake openspec is a POSIX shell script")
	}
	c := &slowCLI{dir: t.TempDir(), project: t.TempDir()}
	if strings.ContainsAny(c.dir, "'\"$`\\\n") {
		t.Skipf("temp dir %q cannot be quoted in the fake script", c.dir)
	}
	src := filepath.Join("..", "..", "testdata", "openspec", "2.2.0", "cli")
	status, err := os.ReadFile(filepath.Join(src, "status-all.json"))
	if err != nil {
		t.Fatal(err)
	}
	list, err := os.ReadFile(filepath.Join(src, "list.json"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"status-all.json": status}
	for i := 0; i < 8; i++ {
		b := bytes.Replace(list, []byte(`"completedTasks": 3`), []byte(fmt.Sprintf(`"completedTasks": %d`, i)), 1)
		if bytes.Equal(b, list) && i != 3 {
			t.Fatal("list.json fixture edit failed")
		}
		files[fmt.Sprintf("list-%d.json", i)] = b
	}
	files["openspec"] = []byte(fmt.Sprintf(`#!/bin/sh
echo "$1" >> '%[1]s/calls.log'
case "$1" in
--version) /bin/sleep 0.1; echo 2.2.0 ;;
status) /bin/sleep 0.6; /bin/cat '%[1]s/status-all.json' ;;
list) /bin/sleep 0.6; /bin/cat "%[1]s/list-$(($$ %% 8)).json" ;;
*) exit 2 ;;
esac
`, c.dir))
	for name, b := range files {
		mode := os.FileMode(0o600)
		if name == "openspec" {
			mode = 0o700
		}
		if err := os.WriteFile(filepath.Join(c.dir, name), b, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", c.dir)
	// Run the new script once before the load: a loaded macOS host can hold
	// the first exec of a freshly written executable for seconds, longer
	// than a short run, and that delay belongs to neither the CLI nor
	// Specwave. calls.log then counts the runs of the load only.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if out, err := exec.CommandContext(ctx, filepath.Join(c.dir, "openspec"), "--version").Output(); err != nil || strings.TrimSpace(string(out)) != "2.2.0" {
		t.Fatalf("fake openspec --version = %q, %v", out, err)
	}
	if err := os.Remove(filepath.Join(c.dir, "calls.log")); err != nil {
		t.Fatal(err)
	}
	return c
}

// options turns the reconciler on with the production runner and the
// smallest openspec.poll_seconds. The load sessions' cwd is outside the
// project and home, so every CLI run happens in the project directory.
func (c *slowCLI) options() *OpenSpecOptions {
	return &OpenSpecOptions{PollInterval: time.Second, ProjectDirs: []string{c.project}}
}

// runs counts the CLI runs by first argument.
func (c *slowCLI) runs(t *testing.T) map[string]int {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(c.dir, "calls.log"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" {
			out[l]++
		}
	}
	return out
}
