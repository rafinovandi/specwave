# Design

## Context

Skills are Markdown instructions the agent follows; the logic lives in the binary. The plugin launcher (`bin/specwave`) already finds or downloads the binary and exits 0 on failure (ARCHITECTURE §10).

## Goals / Non-Goals

**Goals:**
- A short, deterministic skill that calls only documented CLI commands.

**Non-Goals:**
- Running OpenSpec actions from the skill (TRD §1.4).
- Any decision, note, or pause from the terminal through the skill.

## Decisions

- **Skill calls `${CLAUDE_PLUGIN_ROOT}/bin/specwave`, never a bare `specwave`.** Guarantees the plugin's pinned version. Alternative: rely on `PATH`; rejected (version skew).
- **Branch on `status --json` fields, not on text.** The JSON shape is a contract owned by `cli-diagnostics`.
- **Redaction default written into the skill text.** The skill states that `--include-content` requires the user's explicit request in the same turn, so the agent does not infer it.
- **Keep the skill under ~60 lines.** Fewer instructions, fewer ways for the agent to improvise.

## Flows

### HLD

What `/specwave` touches; only `skills/specwave/SKILL.md` is new and every action is an existing CLI command (decision: call `${CLAUDE_PLUGIN_ROOT}/bin/specwave`).

```mermaid
flowchart LR
  user(["Engineer in Claude Code"]) --> sk["/specwave skill NEW"]
  sk --> launcher["CLAUDE_PLUGIN_ROOT/bin/specwave launcher"]
  launcher --> st["status --json"]
  launcher --> sv["serve --detach --open"]
  launcher --> ex["export --session latest"]
  sv --> br["Browser dashboard"]
  ex --> file[("HTML export file")]
```

### LLD

The skill's branches, driven by `status --json` fields (decision: branch on JSON fields, not text).

```mermaid
flowchart TD
  s["/specwave"] --> b{"launcher found the binary?"}
  b -- no --> m["relay install message, session continues"]
  b -- yes --> j["run status --json"]
  j --> o{"user picks"}
  o -- "live dashboard" --> r{"running true?"}
  r -- no --> start["serve --detach --open"]
  r -- yes --> url["print URL"]
  start --> url
  url --> bro{"browser opened?"}
  bro -- no --> ssh["say it could not open a browser"]
  o -- export --> c{"user asked for content?"}
  c -- no --> red["export --session latest, redacted"]
  c -- yes --> inc["export --session latest --include-content"]
  o -- status --> pr["print state, session, changes, and a note if OpenSpec is missing"]
```

### User flow

From typing the command to seeing the result (FR-90…FR-92).

```mermaid
flowchart LR
  a["Type /specwave"] --> b["See three actions"]
  b --> c["Pick live dashboard"]
  c --> d["Browser opens on 127.0.0.1"]
  b --> e["Pick export"] --> f["Get the path of a redacted HTML file"]
  b --> g["Pick status"] --> h["Read stage per change in the terminal"]
```

### System flow

The order of calls for the live dashboard action.

```mermaid
flowchart LR
  skill["SKILL.md instructions"] --> l["bin/specwave launcher"]
  l --> status["specwave status --json"]
  status --> serve["specwave serve --detach --open"]
  serve --> rt["writes .specwave/run/server.json"]
  serve --> open["open browser with token fragment"]
```

### Data stores

What each action reads or writes.

```mermaid
flowchart LR
  rt[(".specwave/run/server.json")] --> status["status --json"]
  sess[(".specwave/sessions/latest/events.jsonl")] --> export["export"]
  export --> html[("run.html in the working directory")]
  serve["serve --detach"] --> rt
```

## Risks / Trade-offs

- [Agent improvises extra steps] → Explicit "do only these commands" wording; a recorded-session check asserts the commands run.
- [Skill name collides with OpenSpec skill matching] → Name is `specwave`, not prefixed `openspec-`, so stage detection ignores it.
