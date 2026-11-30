package archtest

import (
	"fmt"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ClaudeCodeFields are Claude Code hook input field names that are not also
// harness-neutral CrewEvent payload keys (ARCHITECTURE §5: session_id, cwd,
// permission_mode, transcript_path, prompt, error, duration_ms, task_id,
// source, reason, model stay allowed). Only internal/adapter/ may name them
// (TRD §9 harness independence).
//
// agent_id is not listed: besides being a Claude Code field it is the
// neutral key for an agent's id in the projected State (ARCHITECTURE §6,
// Request.agent_id), shared with the TypeScript reducer.
//
// The last line holds Claude Code transcript record fields the context
// meter's parser reads (add-context-meter, internal/adapter/claudecode
// transcript.go). Plain input_tokens is not listed: OpenTelemetry's
// gen_ai.usage.input_tokens is a neutral name (internal/event/otel.go).
var ClaudeCodeFields = []string{
	"agent_transcript_path", "agent_type", "background_tasks",
	"command_args", "command_name", "command_source", "expansion_type",
	"hook_event_name", "is_interrupt", "last_assistant_message",
	"notification_type", "permission_suggestions", "prompt_id",
	"scratchpad_dir", "session_crons", "stop_hook_active", "subagent_type",
	"task_description", "task_subject", "teammate_name", "tool_input",
	"tool_name", "tool_response", "tool_use_id",
	"cache_creation_input_tokens", "cache_read_input_tokens", "isSidechain",
}

// FieldViolation is one string literal naming a harness field outside the
// adapter.
type FieldViolation struct {
	File  string // slash-separated, relative to the scanned root
	Line  int
	Field string
}

func (v FieldViolation) String() string {
	return fmt.Sprintf("%s:%d names harness field %q", v.File, v.Line, v.Field)
}

// fieldExempt are the trees allowed to name harness fields: the adapters,
// and this package, which holds the list.
var fieldExempt = []string{"internal/adapter", "internal/archtest"}

// FieldViolations scans the non-test Go files under root and reports every
// string literal (struct tags included) that contains one of names as a
// whole word, outside internal/adapter/ and internal/archtest/. Comments are
// not scanned. Test files are skipped: they may feed raw hook payloads to
// code that forwards them unread (the specwave hook forwarder). Hidden
// directories, testdata, vendor, and node_modules are skipped.
func FieldViolations(root string, names []string) ([]FieldViolation, error) {
	if len(names) == 0 {
		return nil, nil
	}
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = regexp.QuoteMeta(n)
	}
	re := regexp.MustCompile(`(?:^|[^A-Za-z0-9_])(` + strings.Join(quoted, "|") + `)(?:[^A-Za-z0-9_]|$)`)

	var out []FieldViolation
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			name := d.Name()
			if rel != "." && (strings.HasPrefix(name, ".") || name == "testdata" || name == "vendor" || name == "node_modules") {
				return filepath.SkipDir
			}
			for _, ex := range fieldExempt {
				if rel == ex || strings.HasPrefix(rel, ex+"/") {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fset := token.NewFileSet()
		file := fset.AddFile(rel, -1, len(src))
		var s scanner.Scanner
		s.Init(file, src, nil, 0)
		for {
			pos, tok, lit := s.Scan()
			if tok == token.EOF {
				break
			}
			if tok != token.STRING && tok != token.CHAR {
				continue
			}
			for _, m := range re.FindAllStringSubmatch(lit, -1) {
				out = append(out, FieldViolation{File: rel, Line: fset.Position(pos).Line, Field: m[1]})
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan %s: %w", root, err)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].File != out[j].File {
			return out[i].File < out[j].File
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Field < out[j].Field
	})
	return out, nil
}
