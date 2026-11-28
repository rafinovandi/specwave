// Package config resolves the user-tunable settings of the server (TRD §7.3).
//
// Each key resolves from the highest-priority source that sets it:
// command-line flag, SPECWAVE_* environment variable, project file
// ./.specwave/config.yaml, user file ~/.config/specwave/config.yaml, then the
// built-in default. Load merges the sources key by key, decodes the winners
// into a typed Config, and validates the result once, so every error names
// the key, the source that won, and the allowed values. Unknown keys produce
// warnings, never errors.
//
// A Config is resolved once at start and never changes; there is no reload.
package config

import (
	"fmt"
	"sort"
	"strings"

	"github.com/santekno/specwave/internal/brand"
)

// Configuration keys, as written in config files (TRD §7.3).
const (
	KeyPort                       = "port"
	KeyOpenBrowser                = "open_browser"
	KeyApprovalHoldSeconds        = "approval.hold_seconds"
	KeyInteractionSteer           = "interaction.steer"
	KeyInteractionPauseMaxSeconds = "interaction.pause_max_seconds"
	KeyOpenSpecPollSeconds        = "openspec.poll_seconds"
	KeyStoreDir                   = "store.dir"
	KeyStoreCaptureContent        = "store.capture_content"
	KeyStoreKeep                  = "store.keep"
	KeyExportRedact               = "export.redact"
	KeyUILanguage                 = "ui.language"
)

// Hold-window limits (ARCHITECTURE §7.4, FR-60). The PermissionRequest hook
// in hooks.json has a 150 s timeout; a hold must end before it so the
// terminal prompt still appears. Larger values are rejected, never clamped.
const (
	PermissionHookTimeoutSeconds = 150
	MaxHoldSeconds               = 140
)

// Config is the resolved configuration. Obtain one from Load or Default and
// treat it as read-only.
type Config struct {
	Port        int // KeyPort; 0 picks a free port
	OpenBrowser bool
	Approval    Approval
	Interaction Interaction
	OpenSpec    OpenSpec
	Store       Store
	Export      Export
	UI          UI

	origins map[string]Origin // non-default keys only; never mutated after Load
}

// Approval holds the approval.* keys.
type Approval struct {
	HoldSeconds int
}

// Interaction holds the interaction.* keys.
type Interaction struct {
	Steer           bool
	PauseMaxSeconds int
}

// OpenSpec holds the openspec.* keys.
type OpenSpec struct {
	PollSeconds int
}

// Store holds the store.* keys.
type Store struct {
	Dir            string // as written; relative paths are relative to the project directory
	CaptureContent bool
	Keep           bool // true disables the 30-day retention prune (TRD §8)
}

// Export holds the export.* keys.
type Export struct {
	Redact bool
}

// UI holds the ui.* keys.
type UI struct {
	Language string // "en", "id", or "auto"
}

// Default returns the TRD §7.3 defaults.
func Default() Config {
	return Config{
		Port:        4777,
		OpenBrowser: true,
		Approval:    Approval{HoldSeconds: 120},
		Interaction: Interaction{Steer: false, PauseMaxSeconds: 600},
		OpenSpec:    OpenSpec{PollSeconds: 5},
		Store:       Store{Dir: "./" + brand.DirName, CaptureContent: true, Keep: false},
		Export:      Export{Redact: true},
		UI:          UI{Language: "auto"},
	}
}

// Origin returns where the value of key came from. ok is false for a key
// that does not exist.
func (c Config) Origin(key string) (o Origin, ok bool) {
	if _, ok := defByKey[key]; !ok {
		return Origin{}, false
	}
	if o, set := c.origins[key]; set {
		return o, true
	}
	return Origin{Source: SourceDefault}, true
}

// Keys returns every configuration key in documentation order.
func Keys() []string {
	out := make([]string, len(defs))
	for i, d := range defs {
		out[i] = d.key
	}
	return out
}

// EnvName returns the environment variable that sets key: the upper-cased
// brand name, an underscore, then key upper-cased with "." replaced by "_".
func EnvName(key string) string {
	return envPrefix + strings.ToUpper(strings.ReplaceAll(key, ".", "_"))
}

var envPrefix = strings.ToUpper(brand.Name) + "_"

// Environment variables that share the SPECWAVE_ prefix but are not
// configuration keys. They belong to the hook forwarder and the plugin
// launchers (bin/specwave, bin/specwave.ps1), so Load ignores them without a
// warning (docs/CONFIG.md, "Reserved variables").
var (
	// EnvDebug set to "1" turns on stderr diagnostics in `specwave hook` and
	// in the launchers' hook mode.
	EnvDebug = envPrefix + "DEBUG"
	// EnvReleaseBaseURL replaces the launchers' download base URL; the
	// pinned checksums still apply.
	EnvReleaseBaseURL = envPrefix + "RELEASE_BASE_URL"
	// EnvLauncherProbe is set by a launcher while it asks a candidate binary
	// for its version.
	EnvLauncherProbe = envPrefix + "LAUNCHER_PROBE"
)

var reservedEnv = map[string]bool{EnvDebug: true, EnvReleaseBaseURL: true, EnvLauncherProbe: true}

// ReservedEnv returns the reserved, non-configuration SPECWAVE_* variable
// names, sorted.
func ReservedEnv() []string {
	out := make([]string, 0, len(reservedEnv))
	for k := range reservedEnv {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Source names the kind of place a value came from.
type Source string

// Sources, lowest to highest priority.
const (
	SourceDefault Source = "default"
	SourceUser    Source = "user"
	SourceProject Source = "project"
	SourceEnv     Source = "env"
	SourceFlag    Source = "flag"
)

// Origin locates one value.
type Origin struct {
	Source Source
	Name   string // file path, environment variable, or flag as typed; empty for defaults
	Line   int    // 1-based line in a file; 0 when unknown or not a file
}

// String describes the origin for messages, e.g.
// "project file /p/.specwave/config.yaml, line 3".
func (o Origin) String() string {
	switch o.Source {
	case SourceUser, SourceProject:
		s := string(o.Source) + " file " + o.Name
		if o.Line > 0 {
			s += fmt.Sprintf(", line %d", o.Line)
		}
		return s
	case SourceEnv:
		return "environment variable " + o.Name
	case SourceFlag:
		return "flag " + o.Name
	default:
		return "default"
	}
}

type kind int

const (
	kindInt kind = iota
	kindBool
	kindString
)

func (k kind) String() string {
	switch k {
	case kindInt:
		return "a whole number"
	case kindBool:
		return "true or false"
	default:
		return "a string"
	}
}

// keyDef describes one key: its type, where it lives in Config, and its
// allowed values.
type keyDef struct {
	key  string
	kind kind
	ptr  func(*Config) any // *int, *bool, or *string inside the Config

	min, max int      // kindInt: inclusive range
	tooLarge string   // kindInt: reason used instead of the generic one above max
	oneOf    []string // kindString: allowed values; empty means any non-empty string
}

// defs is the single table of keys, in TRD §7.3 order.
var defs = []keyDef{
	{key: KeyPort, kind: kindInt, min: 0, max: 65535, ptr: func(c *Config) any { return &c.Port }},
	{key: KeyOpenBrowser, kind: kindBool, ptr: func(c *Config) any { return &c.OpenBrowser }},
	{key: KeyApprovalHoldSeconds, kind: kindInt, min: 1, max: MaxHoldSeconds,
		tooLarge: fmt.Sprintf("is too long: the hold window must be at most %d s because the PermissionRequest hook timeout is %d s",
			MaxHoldSeconds, PermissionHookTimeoutSeconds),
		ptr: func(c *Config) any { return &c.Approval.HoldSeconds }},
	{key: KeyInteractionSteer, kind: kindBool, ptr: func(c *Config) any { return &c.Interaction.Steer }},
	{key: KeyInteractionPauseMaxSeconds, kind: kindInt, min: 1, max: 86400, ptr: func(c *Config) any { return &c.Interaction.PauseMaxSeconds }},
	{key: KeyOpenSpecPollSeconds, kind: kindInt, min: 1, max: 3600, ptr: func(c *Config) any { return &c.OpenSpec.PollSeconds }},
	{key: KeyStoreDir, kind: kindString, ptr: func(c *Config) any { return &c.Store.Dir }},
	{key: KeyStoreCaptureContent, kind: kindBool, ptr: func(c *Config) any { return &c.Store.CaptureContent }},
	{key: KeyStoreKeep, kind: kindBool, ptr: func(c *Config) any { return &c.Store.Keep }},
	{key: KeyExportRedact, kind: kindBool, ptr: func(c *Config) any { return &c.Export.Redact }},
	{key: KeyUILanguage, kind: kindString, oneOf: []string{"en", "id", "auto"}, ptr: func(c *Config) any { return &c.UI.Language }},
}

var (
	defByKey = map[string]*keyDef{}
	defByEnv = map[string]*keyDef{}
	sections = map[string]bool{} // "approval", "interaction", ...
)

func init() {
	for i := range defs {
		d := &defs[i]
		defByKey[d.key] = d
		defByEnv[EnvName(d.key)] = d
		parts := strings.Split(d.key, ".")
		for j := 1; j < len(parts); j++ {
			sections[strings.Join(parts[:j], ".")] = true
		}
	}
}

// allowed describes the allowed values of d for error messages.
func (d *keyDef) allowed() string {
	switch {
	case d.kind == kindInt:
		return fmt.Sprintf("%d-%d", d.min, d.max)
	case d.kind == kindBool:
		return "true, false"
	case len(d.oneOf) > 0:
		return strings.Join(d.oneOf, ", ")
	default:
		return "any non-empty path"
	}
}

// FieldError is one invalid value. Error() names the key, the value, the
// source that set it, and the allowed values.
type FieldError struct {
	Key    string
	Value  string // as it appeared, already quoted where useful
	Origin Origin
	Reason string // e.g. "is not allowed"
	Allow  string // allowed values, e.g. "en, id, auto"
}

func (e *FieldError) Error() string {
	return fmt.Sprintf("%s: %s (from %s) %s; allowed values: %s", e.Key, e.Value, e.Origin, e.Reason, e.Allow)
}
