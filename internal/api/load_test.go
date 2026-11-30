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
	"runtime/metrics"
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
func TestHookLoad_NFR01(t *testing.T) {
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
	cfg := config.Default()
	cfg.Store.CaptureContent = true
	var redacted atomic.Int64
	in, err := NewIngest(IngestOptions{Config: cfg, HashKey: testKey, Store: st, redact: countingRedactor(redactorFor(testKey), &redacted)})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	h := NewHandler(Options{Port: port, Ingest: in})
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

	bodies := loadBodies(t, agents)
	big := secretPayload(t, MaxHookBody)
	small := secretPayload(t, 4<<10) // kept with capture on, so the secret reaches the redactor
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: agents * 2}, Timeout: 5 * time.Second}

	var (
		mu        sync.Mutex
		samples   []time.Duration
		bigSample []time.Duration
		bad       atomic.Int64
		sent      atomic.Int64
	)
	// NFR-02 where measurable (stage 3): the peak of the Go runtime's resident
	// estimate while the load runs. Partial scale only: 20 agents and 12,000
	// events here, not 50 agents, 100k events per session, and 10 SSE clients.
	var peak atomic.Uint64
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
	// derived counts the events the parent correlator added (msg.*,
	// spawn_unmatched notes); they are logged but were never submitted.
	var logged, derived uint64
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
			}
			if strings.Contains(string(e.Payload), fakeSecret) {
				return fmt.Errorf("SEC-06: secret in the log: event %s", e.ID)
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
		"1 MiB handler p99 %s, max %s; accepted %d, dropped %d, appended %d, logged %d (derived %d), redacted %d; Go resident peak %.1f MB; strict %v",
		*hookLoad, agents, sent.Load(), len(bigSample), float64(sent.Load())/hookLoad.Seconds(),
		pct(all, .5), pct(all, .95), pct(all, .99), pct(all, 1), pct(bigSample, .99), pct(server, .5), pct(server, .99), pct(server, 1),
		pct(bigServer, .99), pct(bigServer, 1), stats.Accepted, stats.Dropped, stats.Appended, logged, derived, redacted.Load(),
		float64(peak.Load())/1e6, strictTiming())

	if logged-derived != stats.Accepted {
		t.Errorf("FR-11: %d events in the logs (%d derived by the correlator), %d accepted", logged, derived, stats.Accepted)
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
		t.Errorf("NFR-05: %d responses were not 200 {}", bad.Load())
	}
	if stats.Dropped != 0 || stats.Appended != stats.Accepted+derived {
		t.Errorf("FR-11: accepted %d, appended %d (%d derived), dropped %d", stats.Accepted, stats.Appended, derived, stats.Dropped)
	}
	if got := float64(sent.Load()) / hookLoad.Seconds(); got < rate*0.8 {
		t.Errorf("offered rate %.0f/s, want about %d/s", got, rate)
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

// loadBodies gives each agent the observational fixtures with its own
// session (4 sessions) and agent id.
func loadBodies(t *testing.T, agents int) [][][]byte {
	t.Helper()
	var base []map[string]any
	for _, name := range fixtureNames(t) {
		if name == "permission-request.json" {
			continue // held, not observational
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
