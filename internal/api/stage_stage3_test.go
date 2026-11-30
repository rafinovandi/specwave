package api

import (
	"context"
	"io/fs"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santekno/specwave/internal/enrich/stage"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
)

// Stage 3 (QA) additions for add-stage-detection, through the real
// POST /v1/hooks/claude-code route.

// published records what the pipeline publishes, so a test can watch the
// live stream without closing the ingest.
type published struct {
	mu  sync.Mutex
	evs []event.Event
}

func (p *published) Publish(e event.Event, _ []byte) {
	p.mu.Lock()
	p.evs = append(p.evs, e)
	p.mu.Unlock()
}

func (p *published) stages() (out []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, e := range p.evs {
		if e.Kind == event.KindStageEnter && e.Stage != nil {
			out = append(out, e.Stage.ID)
		}
	}
	return out
}

// Spec "Detection never blocks a hook", scenario "Slow skill directory"
// (NFR-01, NFR-05): while skill discovery hangs in its directory read, every
// hook still answers {} well inside the 2 s hook timeout, the session
// pipeline keeps running (stage events from the built-in table are
// published), and Ingest.Close returns when its context ends instead of
// waiting for the hung read.
func TestStageSlowDiscoveryKeepsHooksAndClose(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{}, 1)
	det := stage.New(stage.Options{
		ReadDir: func(string) ([]fs.DirEntry, error) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-release
			return nil, os.ErrNotExist
		},
		Home: "/home/u",
	})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(det.Wait)
	t.Cleanup(unblock) // runs before det.Wait
	pub := &published{}
	it := newIngestT(t, func(o *IngestOptions) {
		o.Stage = det
		o.Publisher = pub
	})

	post := func(name string, body []byte) {
		t.Helper()
		start := time.Now()
		rec := it.post("/v1/hooks/claude-code", body, nil)
		if d := time.Since(start); d >= 2*time.Second {
			t.Errorf("%s answered after %s, over the 2 s hook timeout", name, d)
		}
		assertHookBody(t, rec, "{}")
	}
	post("SessionStart", inSession(t, "session-start.json", nil)) // cwd /workspace/project
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("skill discovery never started")
	}
	post("UserPromptExpansion", inSession(t, "user-prompt-expansion.json", func(m map[string]any) {
		m["command_name"], m["command_args"] = "openspec-apply-change", "add-auth"
	}))
	post("PreToolUse", inSession(t, "pre-tool-use-bash-subagent.json", func(m map[string]any) {
		m["tool_use_id"] = "toolu_slow"
		m["tool_input"] = map[string]any{"command": "openspec validate add-auth --strict"}
	}))

	// The session goroutine is not stuck behind discovery: both stage
	// events, mapped by the built-in table, are published while the read
	// still hangs.
	deadline := time.Now().Add(10 * time.Second)
	for len(pub.stages()) < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := pub.stages(); len(got) != 2 || got[0] != "apply" || got[1] != "verify" {
		t.Fatalf("published stage events %v while discovery hangs, want [apply verify]", got)
	}

	// Drain the pipeline first (Close is idempotent), so the short context
	// below bounds only the wait for discovery, not the log flush.
	drain, cancelDrain := context.WithTimeout(context.Background(), 10*time.Second)
	if err := it.in.Pipeline().Close(drain); err != nil {
		t.Fatalf("pipeline drain: %v", err)
	}
	cancelDrain()
	closed := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		closed <- it.in.Close(ctx)
	}()
	select {
	case err := <-closed:
		closedIngests.Store(it, true)
		if err != nil {
			t.Errorf("Ingest.Close: %v", err)
		}
	case <-time.After(10 * time.Second):
		unblock() // let the test finish; the failure stands
		<-closed
		closedIngests.Store(it, true)
		t.Fatal("Ingest.Close waited for the hung skill directory past its context")
	}
	unblock()

	evs := it.logs(t)[stageWireSession]
	var kinds []event.Kind
	for _, e := range evs {
		kinds = append(kinds, e.Kind)
	}
	want := []event.Kind{event.KindSessionStart, event.KindNote, event.KindStageEnter, event.KindToolPre, event.KindStageEnter}
	if len(kinds) != len(want) {
		t.Fatalf("log kinds %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Fatalf("log kinds %v, want %v", kinds, want)
		}
	}
}

// NFR-05 fail open, with a real detector failure (the derived-id source
// panics on the first call): the trigger stays in the log, the hook answers
// {}, the detector contains its own panic (no pipeline_error note), and the
// next signal of the session is still detected.
func TestStageDetectorPanicKeepsTrigger(t *testing.T) {
	var calls atomic.Int32
	det := stage.New(stage.Options{
		NewID: func() string {
			if calls.Add(1) == 1 {
				panic("derived id source failed")
			}
			return event.NewID()
		},
		ReadDir: func(string) ([]fs.DirEntry, error) { return nil, os.ErrNotExist },
		Home:    "/home/u",
	})
	t.Cleanup(det.Wait)
	it := newIngestT(t, func(o *IngestOptions) { o.Stage = det })
	bash := func(call, cmd string) []byte {
		return inSession(t, "pre-tool-use-bash-subagent.json", func(m map[string]any) {
			m["tool_use_id"] = call
			m["tool_input"] = map[string]any{"command": cmd}
		})
	}
	assertHookBody(t, it.post("/v1/hooks/claude-code", bash("toolu_p1", "openspec archive add-auth"), nil), "{}")
	assertHookBody(t, it.post("/v1/hooks/claude-code", bash("toolu_p2", "openspec validate other-change"), nil), "{}")
	evs := it.logs(t)[stageWireSession]
	if notes := notesOf(t, evs, pipeline.NotePipelineError); len(notes) != 0 {
		t.Errorf("detector panic escaped to the pipeline: %v", notes)
	}
	var kinds []event.Kind
	for _, e := range evs {
		kinds = append(kinds, e.Kind)
	}
	want := []event.Kind{event.KindToolPre, event.KindToolPre, event.KindStageEnter}
	if len(kinds) != len(want) || kinds[0] != want[0] || kinds[1] != want[1] || kinds[2] != want[2] {
		t.Fatalf("log kinds %v, want %v (trigger kept, no stage event from the failed call, next call detected)", kinds, want)
	}
	if evs[2].ChangeID != "other-change" || evs[2].Stage == nil || evs[2].Stage.ID != "verify" {
		t.Errorf("event after the failure: change %q stage %+v, want verify for other-change", evs[2].ChangeID, evs[2].Stage)
	}
}
