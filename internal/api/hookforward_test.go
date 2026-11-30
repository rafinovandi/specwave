package api

import "testing"

func TestHookPath(t *testing.T) {
	if got := HookPath(DefaultHarness); got != "/v1/hooks/claude-code" {
		t.Errorf("HookPath(DefaultHarness) = %q", got)
	}
}

func TestHookForwarderFor(t *testing.T) {
	fw, ok := HookForwarderFor(DefaultHarness)
	if !ok || fw.Event == nil || fw.Held == nil || fw.Allowed == nil || fw.Version == nil {
		t.Fatalf("HookForwarderFor(%q) = %+v, %v", DefaultHarness, fw, ok)
	}
	if ev := fw.Event([]byte(`{"hook_event_name":"PermissionRequest"}`)); ev != "PermissionRequest" || !fw.Held(ev) {
		t.Errorf("Event = %q, Held = %v; want PermissionRequest held", ev, fw.Held(ev))
	}
	if fw.Held("PostToolUse") {
		t.Error("PostToolUse is held")
	}
	if !fw.Allowed("PostToolUse", []byte(`{}`)) || fw.Allowed("PostToolUse", []byte(`{"continue":false}`)) {
		t.Error("Allowed does not follow the hook contract")
	}
	for _, h := range []string{"", "codex", "Claude-Code", "claude-code/../x"} {
		if _, ok := HookForwarderFor(h); ok {
			t.Errorf("HookForwarderFor(%q) is known", h)
		}
	}
}
