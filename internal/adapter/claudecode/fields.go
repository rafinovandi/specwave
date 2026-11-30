package claudecode

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// fields is one decoded JSON object, keyed by exact field name. Accessors
// treat a missing field, null, and a value of the wrong type alike: as
// absent. A payload never fails because one field has an unexpected type
// (FR-13).
type fields map[string]json.RawMessage

// decodeObject decodes raw as a JSON object: one json.Valid pass over the
// body, then splitObject (scan.go). A duplicate key's last value wins, as
// in JavaScript's JSON.parse.
func decodeObject(raw []byte) (fields, bool) {
	if !json.Valid(raw) {
		return nil, false
	}
	return splitObject(raw)
}

// present reports whether k is set to something other than null.
func (f fields) present(k string) bool {
	v, ok := f[k]
	return ok && string(v) != "null"
}

func (f fields) str(k string) string {
	v, ok := f[k]
	if !ok || len(v) == 0 || v[0] != '"' {
		return ""
	}
	s, _ := jsonString(v)
	return s
}

func (f fields) boolp(k string) *bool {
	var b bool
	if v, ok := f[k]; !ok || json.Unmarshal(v, &b) != nil || string(v) == "null" {
		return nil
	}
	return &b
}

// int64p reads a JSON number as an integer, truncating a fraction. Values
// outside the int64 range, and non-numbers, are absent.
func (f fields) int64p(k string) *int64 {
	v, ok := f[k]
	if !ok {
		return nil
	}
	var n json.Number
	if json.Unmarshal(v, &n) != nil || n == "" {
		return nil
	}
	if i, err := n.Int64(); err == nil {
		return &i
	}
	x, err := n.Float64()
	if err != nil || math.IsNaN(x) || x >= math.MaxInt64 || x <= math.MinInt64 {
		return nil
	}
	i := int64(x)
	return &i
}

// raw returns the value of k when it is not null.
func (f fields) raw(k string) json.RawMessage {
	if !f.present(k) {
		return nil
	}
	return f[k]
}

// obj returns k as an object; nil (which reads as empty) otherwise.
func (f fields) obj(k string) fields {
	v, ok := f[k]
	if !ok {
		return nil
	}
	o, _ := splitObject(v)
	return o
}

// count returns the length of the array k, or nil when k is not an array.
func (f fields) count(k string) *int {
	v, ok := f[k]
	if !ok {
		return nil
	}
	n, ok := arrayLen(v)
	if !ok {
		return nil
	}
	return &n
}

// version is a parsed major.minor.patch.
type version [3]int

// parseVersion reads "2.1.332", optionally followed by a space and more
// text ("2.1.332 (Claude Code)", as `claude --version` prints). Each part
// is 1 to 6 digits.
func parseVersion(s string) (version, bool) {
	var v version
	fs := strings.Fields(s)
	if len(fs) == 0 {
		return v, false
	}
	parts := strings.Split(fs[0], ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		if p == "" || len(p) > 6 || strings.TrimLeft(p, "0123456789") != "" {
			return v, false
		}
		v[i], _ = strconv.Atoi(p)
	}
	return v, true
}

func less(a, b version) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// agentEnvPrefix starts the AI_AGENT value Claude Code sets in the
// environment of command hooks, e.g. claude-code_2-1-332_harness (recorded
// on 2.1.332; not in the hooks reference). Hook input itself carries no
// version, and HTTP hooks send User-Agent axios/<version>.
const agentEnvPrefix = "claude-code_"

// VersionFromAgentEnv returns the Claude Code version encoded in an AI_AGENT
// value ("claude-code_2-1-332_harness" gives "2.1.332"), or "" when v has
// another shape. A command-hook forwarder can pass the result as
// adapter.Meta.HarnessVersion.
func VersionFromAgentEnv(v string) string {
	rest, ok := strings.CutPrefix(v, agentEnvPrefix)
	if !ok {
		return ""
	}
	num, _, _ := strings.Cut(rest, "_")
	s := strings.ReplaceAll(num, "-", ".")
	if _, ok := parseVersion(s); !ok || strings.ContainsAny(s, " \t") {
		return ""
	}
	return s
}

// AgentEnv is the environment variable that carries the Claude Code
// version to command hooks (see agentEnvPrefix).
const AgentEnv = "AI_AGENT"

// VersionFromEnviron returns VersionFromAgentEnv of the last AgentEnv entry
// in environ (KEY=value pairs, as os.Environ returns them), or "".
func VersionFromEnviron(environ []string) string {
	v := ""
	for _, kv := range environ {
		if val, ok := strings.CutPrefix(kv, AgentEnv+"="); ok {
			v = val
		}
	}
	return VersionFromAgentEnv(v)
}

// taskNotification is the result of a background agent, which Claude Code
// 2.1.332 delivers to the orchestrator as a UserPromptSubmit whose prompt is
// a <task-notification> block (RESEARCH §5.8). It is not user input.
type taskNotification struct {
	taskID, callID, status, summary, result string
}

const (
	tnOpen  = "<task-notification>"
	tnClose = "</task-notification>"
)

// parseTaskNotification classifies a prompt. Any prompt that starts, after
// leading whitespace, with <task-notification> is a task notification and
// never a user prompt, whatever follows (the agent's report inside <result>
// may quote any tag, including </task-notification>).
//
// <result> runs from its first opening tag to its last closing tag. Ids,
// status and summary are read only from the outer structure, the text
// around that result; if the outer text holds another task-notification
// tag the structure is ambiguous and none of them is read.
func parseTaskNotification(prompt string) (taskNotification, bool) {
	var tn taskNotification
	t := strings.TrimSpace(prompt)
	if !strings.HasPrefix(t, tnOpen) {
		return tn, false
	}
	body := strings.TrimSuffix(t[len(tnOpen):], tnClose)
	outer := body
	if i := strings.Index(body, "<result>"); i >= 0 {
		if j := strings.LastIndex(body, "</result>"); j >= i+len("<result>") {
			tn.result = body[i+len("<result>") : j]
			outer = body[:i] + body[j+len("</result>"):]
		}
	}
	if strings.Contains(outer, tnOpen) || strings.Contains(outer, tnClose) {
		return tn, true
	}
	tn.taskID = strings.TrimSpace(tag(outer, "task-id"))
	tn.callID = strings.TrimSpace(tag(outer, "tool-use-id"))
	tn.status = strings.TrimSpace(tag(outer, "status"))
	tn.summary = tag(outer, "summary")
	return tn, true
}

// tag returns the text of the first <name>...</name> in s.
func tag(s, name string) string {
	open, close := "<"+name+">", "</"+name+">"
	i := strings.Index(s, open)
	if i < 0 {
		return ""
	}
	rest := s[i+len(open):]
	j := strings.Index(rest, close)
	if j < 0 {
		return ""
	}
	return rest[:j]
}
