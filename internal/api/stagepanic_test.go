package api

import (
	"testing"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/config"
	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/pipeline"
)

// stagesOf returns the stage of every pipeline_error note in the logs.
func stagesOf(t *testing.T, logs map[string][]event.Event) []any {
	t.Helper()
	var out []any
	for _, evs := range logs {
		for _, m := range notesOf(t, evs, pipeline.NotePipelineError) {
			out = append(out, m["stage"])
		}
	}
	return out
}

// Spec "Internal failure" (NFR-05, SEC-07), stage 5, through the real
// handler: a redactor that panics on every event answers each hook as usual
// ({} or an empty body for PermissionRequest) and records one
// pipeline_error note per event naming the redact stage.
func TestHookRedactorPanicsOnEveryEvent(t *testing.T) {
	cfg := config.Default()
	cfg.Store.CaptureContent = true
	it := newIngestT(t, func(o *IngestOptions) {
		o.Config = cfg
		o.redact = func(event.Event) (event.Event, bool) { panic("redactor") }
	})
	assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "post-tool-use-bash-subagent.json"), nil), "{}")
	assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "pre-tool-use-bash-subagent.json"), nil), "{}")
	assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "permission-request.json"), nil), "")
	stages := stagesOf(t, it.logs(t))
	if len(stages) != 3 {
		t.Fatalf("pipeline_error stages %v, want three redact notes", stages)
	}
	for _, s := range stages {
		if s != "redact" {
			t.Errorf("stage %v, want redact", s)
		}
	}
}

// An enricher factory that panics: the hook is answered, the event logged,
// and one pipeline_error note names the enrich stage.
func TestHookEnricherFactoryPanic(t *testing.T) {
	it := newIngestT(t, func(o *IngestOptions) {
		o.Enrichers = []func(string) pipeline.Enricher{func(string) pipeline.Enricher { panic("factory") }}
	})
	assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, "post-tool-use-bash-subagent.json"), nil), "{}")
	if stages := stagesOf(t, it.logs(t)); len(stages) != 1 || stages[0] != "enrich" {
		t.Errorf("pipeline_error stages %v, want [enrich]", stages)
	}
}

// escapeAdapter panics in Name once armed, after the registry was built, so
// the panic escapes normalize's recover and reaches ServeHTTP's (QA stage 5
// probe).
type escapeAdapter struct {
	panicAdapter
	armed *bool
}

func (a escapeAdapter) Name() string {
	if *a.armed {
		panic("name")
	}
	return "claude-code"
}

// A panic that reaches ServeHTTP's recover answers the event's default and
// records one pipeline_error note with stage hook.
func TestHookHandlerRecoverNote(t *testing.T) {
	for _, tc := range []struct{ fixture, want string }{{"stop.json", "{}"}, {"permission-request.json", ""}} {
		t.Run(tc.fixture, func(t *testing.T) {
			it := newIngestT(t, nil)
			armed := false
			reg, err := adapter.NewRegistry(escapeAdapter{armed: &armed})
			if err != nil {
				t.Fatal(err)
			}
			it.in.registry = reg
			armed = true
			assertHookBody(t, it.post("/v1/hooks/claude-code", fixture(t, tc.fixture), nil), tc.want)
			armed = false
			if stages := stagesOf(t, it.logs(t)); len(stages) != 1 || stages[0] != "hook" {
				t.Errorf("pipeline_error stages %v, want [hook]", stages)
			}
		})
	}
}
