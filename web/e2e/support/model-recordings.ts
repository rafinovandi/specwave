// Recordings for the show-agent-models browser check (crew-canvas, FR-30,
// SEC-09). Written by the global setup, served by `specwave replay`, and read
// back by the spec, so the WHEN step of a scenario reads its condition from the
// same bytes the server folds. Fixed canonical ULIDs (time part = ts) and fixed
// timestamps from 2026-12-10T09:00:00.000Z in 250 ms steps: no wall clock, so
// every run and every platform replays the same file.
//
//   family  the delta spec's "Family labels" agents: main, a1, a2, a3 with the
//           four model ids of that scenario, each named by the envelope's
//           agent.model the way the context meter reports it (design D1)
//   markup  "Unknown model id shown as text": one sub-agent whose model id is
//           the markup string of that scenario
//
// The "No model" scenario replays the committed golden session
// testdata/sessions/agent-models.events.jsonl (task 4.1), where a2's reading
// carries no model.
import { mkdirSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

const CROCKFORD = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
const T0 = Date.parse('2026-12-10T09:00:00.000Z');
const STEP_MS = 250;

/** A canonical ULID whose time part is `ms` and whose random part is the counter `n`. */
export function ulidAt(ms: number, n: number): string {
  let time = '';
  for (let v = ms, i = 0; i < 10; i++, v = Math.floor(v / 32)) time = CROCKFORD[v % 32]! + time;
  let rand = '';
  for (let v = n, i = 0; i < 16; i++, v = Math.floor(v / 32)) rand = CROCKFORD[v % 32]! + rand;
  return time + rand;
}

export interface AgentRef {
  id: string;
  type?: string;
  parent_id?: string;
  parent_source?: string;
  model?: string;
}

interface Spec {
  agent: AgentRef;
  kind: string;
  payload: Record<string, unknown>;
}

const CWD = '/work/e2e-models';

/** The orchestrator's model in both recordings, from the "Family labels" scenario. */
export const OPUS_ID = 'claude-opus-4-5-20251101';

/** "Family labels": agent id → [type, model id] as the delta spec names them. */
export const FAMILY = {
  main: { type: '', model: OPUS_ID },
  a1: { type: 'backend-engineer', model: 'us.anthropic.claude-sonnet-4-5-20250929-v1:0' },
  a2: { type: 'docs-writer', model: 'claude-3-5-haiku-20241022' },
  a3: { type: 'code-reviewer', model: 'claude-sonnet-4-5[1m]' },
} as const;

/** "Unknown model id shown as text": the sub-agent and its markup model id. */
export const MARKUP = { id: 'x1', type: 'custom-runner', model: '<b>custom-model</b>' } as const;

export const FAMILY_SESSION = 'e2e-show-agent-models-family';
export const MARKUP_SESSION = 'e2e-show-agent-models-markup';

function write(file: string, session: string, specs: Spec[]): void {
  const lines = specs.map((s, i) => {
    const at = T0 + i * STEP_MS;
    return JSON.stringify({
      v: 0,
      id: ulidAt(at, 0),
      ts: new Date(at).toISOString(),
      harness: 'claude-code',
      ...(i === 0 ? { harness_version: '2.1.332' } : {}),
      session_id: session,
      agent: s.agent,
      kind: s.kind,
      payload: s.payload,
    });
  });
  writeFileSync(file, lines.join('\n') + '\n', { mode: 0o600 });
}

const spawn = (id: string, type: string): Spec => ({
  agent: { id, type, parent_id: 'main', parent_source: 'explicit' },
  kind: 'agent.spawn',
  payload: { cwd: CWD },
});

/** A context-meter reading as the tailer sends it: the envelope names the model (design D1). */
const reading = (id: string, model: string, peak: number, window: number): Spec => ({
  agent: { id, model },
  kind: 'usage.tokens',
  payload: { context_tokens: peak, peak_context_tokens: peak, window },
});

const start = (model: string): Spec => ({
  agent: { id: 'main', model },
  kind: 'session.start',
  payload: { cwd: CWD, model, permission_mode: 'default', source: 'startup' },
});

/** Writes both recordings into `dir` and returns their paths. */
export function writeModelRecordings(dir: string): { family: string; markup: string } {
  mkdirSync(dir, { recursive: true });

  const family = join(dir, 'family-labels.events.jsonl');
  write(family, FAMILY_SESSION, [
    start(FAMILY.main.model),
    spawn('a1', FAMILY.a1.type),
    spawn('a2', FAMILY.a2.type),
    spawn('a3', FAMILY.a3.type),
    reading('main', FAMILY.main.model, 48_211, 200_000),
    reading('a1', FAMILY.a1.model, 9_100, 200_000),
    reading('a2', FAMILY.a2.model, 5_200, 200_000),
    reading('a3', FAMILY.a3.model, 120_000, 1_000_000),
  ]);

  const markup = join(dir, 'markup-model.events.jsonl');
  write(markup, MARKUP_SESSION, [
    start(OPUS_ID),
    spawn(MARKUP.id, MARKUP.type),
    // A custom id is not in the meter's window table, so the reading has no window (FR-51).
    reading(MARKUP.id, MARKUP.model, 3_000, 0),
  ]);

  return { family, markup };
}
