package adapter_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/adapter"
	"github.com/santekno/specwave/internal/adapter/claudecode"
	"github.com/santekno/specwave/internal/event"
)

// Task 2.1: the registry resolves claude-code; its decision rendering
// (add-approval-broker) refuses a decision with no human behind it.
func TestRegistryResolvesClaudeCode(t *testing.T) {
	r, err := adapter.NewRegistry(claudecode.New(claudecode.Options{}))
	if err != nil {
		t.Fatal(err)
	}
	a, ok := r.Lookup("claude-code")
	if !ok || a.Name() != claudecode.Harness {
		t.Fatalf("Lookup(claude-code) = %v, %v", a, ok)
	}
	body, err := a.Decision(adapter.Decision{Outcome: adapter.OutcomeAllow})
	if err == nil || len(body) != 0 {
		t.Errorf("Decision without By = %q, %v; want no body and an error", body, err)
	}
	if _, ok := r.Lookup("codex"); ok {
		t.Error("codex resolved before it exists")
	}
	if got := r.Names(); !reflect.DeepEqual(got, []string{"claude-code"}) {
		t.Errorf("Names = %v", got)
	}
}

type named string

func (n named) Name() string { return string(n) }
func (named) Normalize([]byte, adapter.Meta) ([]event.Event, error) {
	return nil, nil
}
func (named) Permission([]byte) (*adapter.PermissionRequest, bool) { return nil, false }
func (named) Decision(adapter.Decision) ([]byte, error)            { return nil, nil }
func (named) Note(event.Kind, string) ([]byte, bool)               { return nil, false }
func (named) Pause(event.Event) ([]byte, bool)                     { return nil, false }
func (named) TranscriptPath(_, _, _ string) string                 { return "" }

func TestRegistryErrors(t *testing.T) {
	tests := []struct {
		name string
		in   []adapter.Adapter
		want string
	}{
		{"nil", []adapter.Adapter{nil}, "nil adapter"},
		{"duplicate", []adapter.Adapter{named("x"), named("x")}, "duplicate"},
		{"traversal name", []adapter.Adapter{named("../x")}, "invalid name"},
		{"empty name", []adapter.Adapter{named("")}, "invalid name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := adapter.NewRegistry(tt.in...); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
		})
	}
	var r *adapter.Registry
	if _, ok := r.Lookup("claude-code"); ok || r.Names() != nil {
		t.Error("nil registry resolved something")
	}
	empty, err := adapter.NewRegistry()
	if err != nil || len(empty.Names()) != 0 {
		t.Errorf("empty registry: %v %v", empty.Names(), err)
	}
}
