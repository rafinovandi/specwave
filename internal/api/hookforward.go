package api

import "github.com/santekno/specwave/internal/adapter/claudecode"

// HookPathPrefix is the route prefix of the hook endpoint,
// POST /v1/hooks/{harness} (ARCHITECTURE §8).
const HookPathPrefix = "/v1/hooks/"

// HookPath returns the hook endpoint path for harness.
func HookPath(harness string) string { return HookPathPrefix + harness }

// DefaultHarness is the harness `hook` forwards for when none is named.
const DefaultHarness = claudecode.Harness

// HookForwarder is the harness-specific part of the `hook` command forwarder
// (change add-hook-forwarder). The command itself stays harness-neutral.
type HookForwarder struct {
	// Event returns the hook event named in payload, or "" when unknown.
	Event func(payload []byte) string
	// Held reports whether the server may hold its answer to event for a
	// human decision, so the forwarder waits past the hold window.
	Held func(event string) bool
	// Allowed reports whether a response body to event, already known to be
	// one JSON object, is a contract shape that may be printed on stdout.
	// The hook handler applies the same check to responder output.
	Allowed func(event string, body []byte) bool
	// Version returns the harness version found in a command hook's
	// environment (KEY=value pairs), or "" (FR-14, ADR-033). The forwarder
	// sends it as forward.HarnessVersionHeader.
	Version func(environ []string) string
}

// HookForwarderFor returns the forwarder parts for harness, or false for a
// harness Specwave has no adapter for.
func HookForwarderFor(harness string) (HookForwarder, bool) {
	switch harness {
	case claudecode.Harness:
		return HookForwarder{
			Event:   claudecode.HookEventName,
			Held:    claudecode.Held,
			Allowed: claudecode.ResponseAllowed,
			Version: claudecode.VersionFromEnviron,
		}, true
	}
	return HookForwarder{}, false
}
