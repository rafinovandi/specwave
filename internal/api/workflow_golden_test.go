package api_test

// Workflow run golden sessions (add-workflow-runs, FR-36, FR-37, ADR-059).
// The recorded Claude Code 2.1.332 workflow payloads of spike-workflow-hooks
// (testdata/hooks/claude-code/2.1.332/workflow-*.json) are re-addressed into
// sessions, normalized by the real claudecode adapter and enriched by the
// correlator, as the ingest pipeline runs them. The output is the golden log
// testdata/sessions/workflow-<name>.events.jsonl; its .state.json is the
// projector's (internal/project) and the TypeScript reducer's parity input.
//
// Regenerate: go test ./internal/api -run TestWorkflowGoldens -update-workflow
// then: go test ./internal/project -run TestGoldenSessions -update

import (
	"flag"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/santekno/specwave/internal/event"
	"github.com/santekno/specwave/internal/project"
)

var updateWorkflow = flag.Bool("update-workflow", false, "rewrite the workflow run golden logs in testdata/sessions")

// wfLaunch is the Workflow tool call (PreToolUse, then PostToolUse with the
// run's ids). errText makes the result report a failed script check.
func (s *sim) wfLaunch(call, run, task, name, errText string) {
	s.hook("workflow-pre-tool-use", func(m map[string]any) {
		m["tool_use_id"] = call
		m["tool_input"] = map[string]any{"name": name}
	})
	s.hook("workflow-post-tool-use", func(m map[string]any) {
		m["tool_use_id"] = call
		m["tool_input"] = map[string]any{"name": name, "script": "export const meta = { name: '" + name + "' }\n"}
		r := m["tool_response"].(map[string]any)
		r["runId"], r["taskId"], r["workflowName"], r["summary"] = run, task, name, "Workflow "+name
		r["transcriptDir"] = transcriptDir + s.session + "/subagents/workflows/" + run
		r["scriptPath"] = transcriptDir + s.session + "/workflows/scripts/" + name + "-" + run + ".js"
		if errText != "" {
			r["error"] = errText
		}
	})
}

// wfTasks is a background_tasks list with one running workflow entry per
// task id.
func wfTasks(tasks ...string) []any {
	out := []any{}
	for _, t := range tasks {
		out = append(out, map[string]any{"id": t, "type": "workflow", "status": "running",
			"description": "Workflow " + t, "name": "wf-" + t})
	}
	return out
}

// wfTurnEnd is the orchestrator's Stop with its background task list.
func (s *sim) wfTurnEnd(tasks ...string) {
	s.hook("workflow-stop-background-tasks", func(m map[string]any) {
		m["background_tasks"] = wfTasks(tasks...)
		m["last_assistant_message"] = "Waiting for the workflow."
	})
}

// wfStarted is a workflow agent's SubagentStart (no run named).
func (s *sim) wfStarted(agent, typ string) {
	s.hook("workflow-subagent-start", func(m map[string]any) { as(m, agent, typ) })
}

// wfBash is one Bash call inside a workflow agent.
func (s *sim) wfBash(agent, typ, call, cmd string) {
	s.hook("workflow-pre-tool-use-bash-agent", func(m map[string]any) {
		as(m, agent, typ)
		m["tool_use_id"] = call
		m["tool_input"] = map[string]any{"command": cmd, "description": "Run " + cmd}
	})
}

// wfStopped is a workflow agent's SubagentStop: its transcript path names
// the run (the explicit link). tasks is the background task list it carries.
func (s *sim) wfStopped(agent, typ, run, text string, tasks ...string) {
	s.hook("workflow-subagent-stop", func(m map[string]any) {
		as(m, agent, typ)
		m["agent_transcript_path"] = transcriptDir + s.session + "/subagents/workflows/" + run + "/agent-" + agent + ".jsonl"
		m["last_assistant_message"] = text
		m["background_tasks"] = wfTasks(tasks...)
	})
}

// wfNotified is the task-notification that ends a run.
func (s *sim) wfNotified(call, task, status string) {
	s.hook("workflow-user-prompt-submit-task-notification", func(m map[string]any) {
		summary := "Dynamic workflow \"Workflow " + task + "\" " + status
		m["prompt"] = "<task-notification>\n<task-id>" + task + "</task-id>\n<tool-use-id>" + call +
			"</tool-use-id>\n<output-file>/tmp/claude/-workspace-project/" + s.session + "/tasks/" + task +
			".output</output-file>\n<status>" + status + "</status>\n<summary>" + summary + "</summary>\n</task-notification>"
	})
}

// wfWant is what a workflow golden must project.
type wfWant struct {
	runs  map[string]string    // run id → status
	links map[string][2]string // agent → (run id, link source)
	// members per run, in order
	members map[string][]string
}

type wfScenario struct {
	name string
	run  func(s *sim)
	want wfWant
}

func wfScenarios() []wfScenario {
	const typ = "workflow-subagent"
	return []wfScenario{
		{
			// Spec "Run launched", "Run reported finished", "One run in flight".
			name: "workflow-one-run",
			run: func(s *sim) {
				s.start()
				s.wfLaunch("toolu_wf_f0_01", "wf_f0000001-aaa", "wf0task01", "review-changes", "")
				s.wfTurnEnd("wf0task01")
				for i, a := range []string{"af0000000000000a1", "af0000000000000a2", "af0000000000000a3"} {
					s.wfStarted(a, typ)
					s.wfBash(a, typ, "toolu_b_f0_0"+string(rune('1'+i)), "echo wf-"+a[len(a)-2:])
				}
				for _, a := range []string{"af0000000000000a1", "af0000000000000a2", "af0000000000000a3"} {
					s.wfStopped(a, typ, "wf_f0000001-aaa", "wf-"+a[len(a)-2:], "wf0task01")
				}
				s.wfNotified("toolu_wf_f0_01", "wf0task01", "completed")
				s.wfTurnEnd()
				s.end()
			},
			want: wfWant{
				runs: map[string]string{"wf_f0000001-aaa": "done"},
				links: map[string][2]string{
					"af0000000000000a1": {"wf_f0000001-aaa", "explicit"},
					"af0000000000000a2": {"wf_f0000001-aaa", "explicit"},
					"af0000000000000a3": {"wf_f0000001-aaa", "explicit"},
				},
				members: map[string][]string{"wf_f0000001-aaa": {"af0000000000000a1", "af0000000000000a2", "af0000000000000a3"}},
			},
		},
		{
			// Spec "Script fails its check"; a run that leaves the
			// background list before its failed notification (spike run 04).
			name: "workflow-failed-run",
			run: func(s *sim) {
				s.start()
				s.wfLaunch("toolu_wf_f1_01", "wf_f1000001-bad", "wf1task01", "broken-check", "Script check failed: unknown phase")
				s.wfLaunch("toolu_wf_f1_02", "wf_f1000002-thr", "wf1task02", "runtime-throw", "")
				s.wfStarted("af1000000000000b1", typ)
				s.wfStopped("af1000000000000b1", typ, "wf_f1000002-thr", "partial", "wf1task02")
				s.wfTurnEnd()
				s.wfNotified("toolu_wf_f1_02", "wf1task02", "failed")
				s.end()
			},
			want: wfWant{
				runs:    map[string]string{"wf_f1000001-bad": "failed", "wf_f1000002-thr": "failed"},
				links:   map[string][2]string{"af1000000000000b1": {"wf_f1000002-thr", "explicit"}},
				members: map[string][]string{"wf_f1000001-bad": {}, "wf_f1000002-thr": {"af1000000000000b1"}},
			},
		},
		{
			// Spec "Two runs in flight" and "Golden session folds
			// identically": agents start unlinked and are linked at their
			// stop, where the harness names the run.
			name: "workflow-two-runs",
			run: func(s *sim) {
				s.start()
				s.wfLaunch("toolu_wf_f2_01", "wf_f2000001-one", "wf2task01", "scout", "")
				s.wfLaunch("toolu_wf_f2_02", "wf_f2000002-two", "wf2task02", "report", "")
				s.wfTurnEnd("wf2task01", "wf2task02")
				s.wfStarted("af2000000000000c1", typ)
				s.wfStarted("af2000000000000c2", typ)
				s.wfStopped("af2000000000000c1", typ, "wf_f2000001-one", "c1 done", "wf2task01", "wf2task02")
				s.wfNotified("toolu_wf_f2_01", "wf2task01", "completed")
				s.wfStopped("af2000000000000c2", typ, "wf_f2000002-two", "c2 done", "wf2task02")
				s.wfNotified("toolu_wf_f2_02", "wf2task02", "completed")
				s.wfTurnEnd()
				s.end()
			},
			want: wfWant{
				runs: map[string]string{"wf_f2000001-one": "done", "wf_f2000002-two": "done"},
				links: map[string][2]string{
					"af2000000000000c1": {"wf_f2000001-one", "explicit"},
					"af2000000000000c2": {"wf_f2000002-two", "explicit"},
				},
				members: map[string][]string{"wf_f2000001-one": {"af2000000000000c1"}, "wf_f2000002-two": {"af2000000000000c2"}},
			},
		},
		{
			// Spec "Agent spawned by an Agent call during a run" and "One
			// run in flight" (inferred at start, before the stop).
			name: "workflow-beside-agent",
			run: func(s *sim) {
				s.start()
				s.wfLaunch("toolu_wf_f3_01", "wf_f3000001-mix", "wf3task01", "one-agent", "")
				s.spawnCall(event.MainAgentID, "", "toolu_ag_f3_01", "general-purpose", "Echo plain-agent.", false)
				s.started("toolu_ag_f3_01", "af3000000000000d1", "general-purpose")
				s.wfStarted("af3000000000000d2", typ)
				s.wfBash("af3000000000000d2", typ, "toolu_b_f3_01", "echo wf-d2")
				s.bash("af3000000000000d1", "general-purpose", "toolu_b_f3_02", "echo plain-agent")
				s.stopped("af3000000000000d1", "general-purpose", "plain-agent")
				s.result("toolu_ag_f3_01", "af3000000000000d1", "plain-agent")
				s.wfTurnEnd("wf3task01")
				s.end()
			},
			want: wfWant{
				runs: map[string]string{"wf_f3000001-mix": "unknown"},
				links: map[string][2]string{
					"af3000000000000d1": {"", ""},
					"af3000000000000d2": {"wf_f3000001-mix", "inferred"},
				},
				members: map[string][]string{"wf_f3000001-mix": {"af3000000000000d2"}},
			},
		},
		{
			// Spec "No end signal": the session ends with the run running.
			name: "workflow-no-end-signal",
			run: func(s *sim) {
				s.start()
				s.wfLaunch("toolu_wf_f4_01", "wf_f4000001-end", "wf4task01", "long-run", "")
				s.wfStarted("af4000000000000e1", typ)
				s.wfTurnEnd("wf4task01")
				s.end()
			},
			want: wfWant{
				runs:    map[string]string{"wf_f4000001-end": "unknown"},
				links:   map[string][2]string{"af4000000000000e1": {"wf_f4000001-end", "inferred"}},
				members: map[string][]string{"wf_f4000001-end": {"af4000000000000e1"}},
			},
		},
	}
}

// TestWorkflowGoldens builds the workflow golden logs and checks their
// projection against the spec scenarios (FR-36, FR-37, TRD R2).
func TestWorkflowGoldens(t *testing.T) {
	for i, sc := range wfScenarios() {
		t.Run(sc.name, func(t *testing.T) {
			s := newSim(t, 0x30+i, i%2 == 0)
			sc.run(s)
			checkLog(t, s.log)
			st := project.Fold(s.log)
			if len(st.Workflows) != len(sc.want.runs) {
				t.Errorf("%d runs projected, want %d", len(st.Workflows), len(sc.want.runs))
			}
			for id, status := range sc.want.runs {
				w := st.Workflows[id]
				if w == nil {
					t.Errorf("run %s not projected", id)
					continue
				}
				if w.Status != status {
					t.Errorf("run %s status %q, want %q", id, w.Status, status)
				}
				if (status == "done" || status == "failed") == w.EndedAt.IsZero() {
					t.Errorf("run %s status %s ended_at %v", id, status, w.EndedAt)
				}
				if !reflect.DeepEqual(w.Members, sc.want.members[id]) {
					t.Errorf("run %s members %v, want %v", id, w.Members, sc.want.members[id])
				}
				if w.Name == "" || w.AgentID != event.MainAgentID {
					t.Errorf("run %s name %q agent %q", id, w.Name, w.AgentID)
				}
			}
			for agent, want := range sc.want.links {
				a := st.Agents[agent]
				if a == nil {
					t.Fatalf("agent %s not projected", agent)
				}
				if got := [2]string{a.WorkflowRun, a.WorkflowLink}; got != want {
					t.Errorf("agent %s link %v, want %v", agent, got, want)
				}
			}
			// Harness field names never key a workflow or agent payload
			// (archtest checks the code; this checks the data). A captured
			// tool.post output is the harness's own value, kept as content.
			for _, e := range s.log {
				if e.Kind != event.KindWorkflowRun && e.Kind != event.KindAgentSpawn && e.Kind != event.KindAgentStop {
					continue
				}
				for _, k := range []string{`"runId"`, `"taskId"`, `"workflowName"`, `"background_tasks"`} {
					if strings.Contains(string(e.Payload), k) {
						t.Errorf("%s payload holds harness key %s", e.Kind, k)
					}
				}
			}
			compareFileUpdate(t, filepath.Join(fixtureRoot, "sessions", sc.name+".events.jsonl"), encodeLog(t, s.log), compareLog,
				*updateWorkflow, "-update-workflow")
		})
	}
}
