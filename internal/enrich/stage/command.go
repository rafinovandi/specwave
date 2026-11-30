package stage

import (
	"path"
	"regexp"
	"strings"

	"github.com/santekno/specwave/internal/event"
)

// Limits on the work done for one command line. A command longer than
// maxCommand is only scanned up to that length: detection is best effort and
// must stay cheap (it runs in the session's pipeline goroutine).
const (
	maxCommand     = 64 << 10
	maxSegments    = 64
	maxSegmentToks = 256
	maxShellDepth  = 2
)

// invocation is one recognised `openspec` command inside a shell command.
type invocation struct {
	// sub is the openspec sub-command: new, instructions, validate, archive,
	// status, list, show or view.
	sub string
	// stage is the stage the command moves a change into, "" when the
	// command only reads state (status, list, show, bulk validate).
	stage string
	// change is the change id the arguments name, "" when none does.
	change string
	// exitOnSuccess is true for archive: its successful tool.post ends the
	// stage (FR-21).
	exitOnSuccess bool
}

// artifactStage maps `openspec instructions <artifact>` to a stage for the
// default spec-driven schema (ARCHITECTURE §7.1). An artifact not listed
// (custom schemas, v0.3) gives no stage.
var artifactStage = map[string]string{
	"proposal": event.StagePropose,
	"specs":    event.StageSpecs,
	"design":   event.StageDesign,
	"tasks":    event.StageTasks,
	"apply":    event.StageApply,
	"archive":  event.StageArchive,
}

// valueFlags are the `openspec` flags that take a separate value, so the
// value is not read as a positional argument.
var valueFlags = map[string]bool{
	"--change": true, "--schema": true, "--store": true, "--type": true,
	"--report": true, "--concurrency": true, "--language": true,
	"--tools": true, "--profile": true, "--scope": true,
}

// bulkFlags make validate run over many items, so no single change is named.
var bulkFlags = []string{"--all", "--changes", "--specs", "--archived"}

var (
	changeID  = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
)

// validChange reports whether s can be a change id: OpenSpec names are
// kebab-case, and the id must also pass event.ValidIdent because it becomes
// event.change_id and later a CLI argument.
func validChange(s string) bool {
	return changeID.MatchString(s) && event.ValidIdent(s)
}

// parseCommand returns every openspec invocation in a shell command line.
// It splits on `&&`, `||`, `;`, `|`, `&`, newlines, parentheses and
// backticks outside quotes, and reads `bash -c '<script>'` one or two
// levels deep. It never executes or expands anything.
func parseCommand(cmd string) []invocation {
	return parseShell(cmd, 0)
}

func parseShell(cmd string, depth int) []invocation {
	if len(cmd) > maxCommand {
		cmd = cmd[:maxCommand]
	}
	var out []invocation
	for _, seg := range splitSegments(cmd) {
		out = append(out, segmentInvocations(seg, depth)...)
	}
	return out
}

// splitSegments tokenises cmd into command segments of words. Quotes group
// words and are removed; a backslash escapes the next character outside
// single quotes; `#` at the start of a word begins a comment.
func splitSegments(s string) [][]string {
	var (
		segs  [][]string
		cur   []string
		word  strings.Builder
		inTok bool
		quote byte
	)
	flushWord := func() {
		if inTok {
			if len(cur) < maxSegmentToks {
				cur = append(cur, word.String())
			}
			word.Reset()
			inTok = false
		}
	}
	flushSeg := func() {
		flushWord()
		if len(cur) > 0 && len(segs) < maxSegments {
			segs = append(segs, cur)
		}
		cur = nil
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			} else {
				word.WriteByte(c)
			}
		case quote == '"':
			switch {
			case c == '"':
				quote = 0
			case c == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`", s[i+1]) >= 0:
				i++
				word.WriteByte(s[i])
			default:
				word.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote = c
			inTok = true
		case c == '\\':
			if i+1 < len(s) {
				i++
				word.WriteByte(s[i])
				inTok = true
			}
		case c == '#' && !inTok:
			for i < len(s) && s[i] != '\n' {
				i++
			}
			flushSeg()
		case c == ' ' || c == '\t' || c == '\r':
			flushWord()
		case c == '\n' || c == ';' || c == '|' || c == '&' || c == '(' || c == ')' || c == '`':
			flushSeg()
		default:
			word.WriteByte(c)
			inTok = true
		}
	}
	flushSeg()
	return segs
}

// shells whose `-c` argument is read as a nested script.
var shells = map[string]bool{"bash": true, "sh": true, "zsh": true, "dash": true}

// wrappers that run the command that follows them.
var wrappers = map[string]bool{"env": true, "command": true, "exec": true, "time": true, "nohup": true}

// packageRunners start a package binary: `npx openspec`, `pnpm exec openspec`.
var (
	fetchRunners = map[string]bool{"npx": true, "pnpx": true, "bunx": true}
	pkgManagers  = map[string]bool{"npm": true, "pnpm": true, "yarn": true, "bun": true}
	runnerVerbs  = map[string]bool{"exec": true, "dlx": true, "x": true, "run": true, "run-script": true}
)

func segmentInvocations(tok []string, depth int) []invocation {
	i := 0
	for i < len(tok) && (envAssign.MatchString(tok[i]) || wrappers[tok[i]]) {
		i++
	}
	if i >= len(tok) {
		return nil
	}
	name := path.Base(strings.ReplaceAll(tok[i], `\`, "/"))
	rest := tok[i+1:]
	switch {
	case shells[name]:
		if depth >= maxShellDepth {
			return nil
		}
		for j, t := range rest {
			if strings.HasPrefix(t, "-") && !strings.HasPrefix(t, "--") && strings.Contains(t, "c") && j+1 < len(rest) {
				return parseShell(rest[j+1], depth+1)
			}
		}
		return nil
	case isOpenspecBinary(name):
		return oneInvocation(rest)
	case fetchRunners[name], pkgManagers[name]:
		return oneInvocation(afterPackage(rest))
	}
	return nil
}

func isOpenspecBinary(name string) bool {
	switch name {
	case "openspec", "openspec.cmd", "openspec.exe":
		return true
	}
	return false
}

// isOpenspecPackage reports whether a package argument names OpenSpec:
// `openspec`, `@fission-ai/openspec`, either with an `@version` suffix.
func isOpenspecPackage(s string) bool {
	s = strings.TrimPrefix(s, "@fission-ai/")
	if i := strings.LastIndexByte(s, '@'); i > 0 {
		s = s[:i]
	}
	return s == "openspec"
}

// afterPackage skips runner flags and verbs and returns the arguments after
// the OpenSpec package, or nil when the runner does not start OpenSpec.
func afterPackage(rest []string) []string {
	for i := 0; i < len(rest); i++ {
		t := rest[i]
		switch {
		case t == "--":
			continue
		case strings.HasPrefix(t, "-"):
			if t == "-p" || t == "--package" {
				i++ // its value names a package; the package to run follows
			}
		case runnerVerbs[t]:
		case isOpenspecPackage(t):
			after := rest[i+1:]
			if len(after) > 0 && after[0] == "--" {
				after = after[1:] // `npm run openspec -- archive x`
			}
			return after
		default:
			return nil
		}
	}
	return nil
}

// oneInvocation reads the arguments after `openspec`.
func oneInvocation(args []string) []invocation {
	var pos []string
	flags := map[string]string{}
	end := false
	sub := ""
	for i := 0; i < len(args); i++ {
		t := args[i]
		switch {
		case end:
			pos = append(pos, t)
		case t == "--":
			end = true
		case strings.HasPrefix(t, "--"):
			name, val, hasVal := strings.Cut(t, "=")
			if !hasVal && valueFlags[name] && i+1 < len(args) {
				i++
				val = args[i]
			}
			flags[name] = val
		case strings.HasPrefix(t, "-") && len(t) > 1:
			flags[t] = ""
		case sub == "":
			sub = t
		default:
			pos = append(pos, t)
		}
	}
	if sub == "" {
		return nil
	}
	if _, ok := flags["--help"]; ok {
		return nil
	}
	if _, ok := flags["-h"]; ok {
		return nil
	}
	return mapSubcommand(sub, pos, flags)
}

func first(pos []string) string {
	if len(pos) > 0 {
		return pos[0]
	}
	return ""
}

func ifChange(s string) string {
	if validChange(s) {
		return s
	}
	return ""
}

// mapSubcommand turns a parsed openspec sub-command into invocations
// (ARCHITECTURE §7.1 command -> stage table).
func mapSubcommand(sub string, pos []string, flags map[string]string) []invocation {
	switch sub {
	case "new":
		if first(pos) == "change" && len(pos) > 1 {
			return []invocation{{sub: sub, stage: event.StagePropose, change: ifChange(pos[1])}}
		}
	case "instructions":
		return []invocation{{sub: sub, stage: artifactStage[first(pos)], change: ifChange(flags["--change"])}}
	case "validate":
		for _, f := range bulkFlags {
			if _, ok := flags[f]; ok {
				return []invocation{{sub: sub}}
			}
		}
		if flags["--type"] == "spec" {
			return []invocation{{sub: sub}}
		}
		return []invocation{{sub: sub, stage: event.StageVerify, change: ifChange(first(pos))}}
	case "archive":
		return []invocation{{sub: sub, stage: event.StageArchive, change: ifChange(first(pos)), exitOnSuccess: true}}
	case "status":
		return []invocation{{sub: sub, change: ifChange(flags["--change"])}}
	case "show":
		return []invocation{{sub: sub, change: ifChange(first(pos))}}
	case "list", "view":
		return []invocation{{sub: sub}}
	}
	return nil
}
