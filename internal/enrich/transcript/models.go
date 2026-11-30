package transcript

import "strings"

// windows maps a model id prefix to its context window in tokens. It is the
// only place windows are defined: to add a model, add one entry here and
// its documented id to knownModelIDs in models_test.go (the test fails for
// an entry that prefixes no documented id). A prefix matches a model id
// equal to it or continuing with '-' or '@' (dated and Vertex ids:
// claude-sonnet-4-5-20250929, claude-opus-4-1@20250805). The longest
// matching prefix wins.
//
// Only models whose standard window is documented are listed; any other id
// (the Claude 5 family included, until a cited source is added) gets no
// denominator (FR-51). Never guess a window: a wrong denominator shows a
// wrong percentage, while a missing one only hides it.
var windows = map[string]int64{
	"claude-3":        200_000, // claude-3-opus, claude-3-5-sonnet, claude-3-7-sonnet, claude-3-5-haiku, …
	"claude-opus-4":   200_000, // claude-opus-4, -4-1, -4-5
	"claude-sonnet-4": 200_000, // claude-sonnet-4, -4-5 (1M beta: see Window)
	"claude-haiku-4":  200_000, // claude-haiku-4-5
}

// windowSuffix1M marks Claude Code's 1M-context model aliases
// (claude-sonnet-4-5[1m]).
const windowSuffix1M = "[1m]"

// Window returns the context window of model in tokens, or 0 when the model
// is not in the shipped table. A provider prefix up to "claude-" after a
// dot (us.anthropic.claude-…) is ignored, and a "[1m]" suffix gives
// 1,000,000.
func Window(model string) int64 {
	if model == "" {
		return 0
	}
	if strings.HasSuffix(model, windowSuffix1M) {
		return 1_000_000
	}
	if i := strings.Index(model, "claude-"); i > 0 && model[i-1] == '.' {
		model = model[i:]
	}
	var best string
	for p := range windows {
		if len(p) > len(best) && prefixMatch(model, p) {
			best = p
		}
	}
	return windows[best]
}

// prefixMatch reports whether model is p or starts with p followed by '-'
// or '@'.
func prefixMatch(model, p string) bool {
	if !strings.HasPrefix(model, p) {
		return false
	}
	rest := model[len(p):]
	return rest == "" || rest[0] == '-' || rest[0] == '@'
}

// windowFor is the window reported with peak: Window(model), or 0 when the
// peak is above it, which shows the session runs with a larger window than
// the table knows for that id.
func windowFor(model string, peak int64) int64 {
	w := Window(model)
	if peak > w {
		return 0
	}
	return w
}
