// Reducer parity (dashboard-live-state › Reducer parity with the server
// projector; ARCHITECTURE §12): every golden session in testdata/sessions is
// folded by the TypeScript reducer and compared, as parsed JSON, with the
// state the Go projector wrote for it. The rule table the port follows is
// testdata/sessions/README.md.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { EVENTS, SESSIONS_DIR as dir, expectedStatePath } from '../test/goldens';
import { applyAll, emptyState, fold, hydrate } from './store';
import type { CrewEvent, State } from './types';

// A browser decodes the response bytes as UTF-8, replacing invalid bytes.
const utf8 = (path: string): string => new TextDecoder('utf-8').decode(readFileSync(path));

function readEvents(name: string): CrewEvent[] {
  return utf8(join(dir, name + EVENTS))
    .split('\n')
    .filter((line) => line.trim() !== '')
    .map((line) => JSON.parse(line) as CrewEvent);
}

// The expected projection: <name>.state.json, or demo.expected.json for the bundled demo.
const readState = (name: string): unknown => JSON.parse(utf8(expectedStatePath(name) ?? join(dir, name + '.state.json')));

/** The state as the server would send it: the JSON the reducer's State encodes to. */
const wire = (s: State): unknown => JSON.parse(JSON.stringify(s));

// Only sessions that have both files; the Go tests insist on the pairing.
const sessions = readdirSync(dir)
  .filter((f) => f.endsWith(EVENTS))
  .map((f) => f.slice(0, -EVENTS.length))
  .filter((name) => expectedStatePath(name) !== null)
  .sort();

describe('golden sessions (NFR-07, ARCHITECTURE §12 reducer parity)', () => {
  it('finds the shared set', () => {
    // A path mistake must not turn this suite into a pass over nothing.
    expect(sessions.length).toBeGreaterThanOrEqual(17);
  });

  it('includes the bundled demo session (FR-73)', () => {
    // demo.expected.json is the demo's expected projection; a filter that
    // only knows <name>.state.json would skip the demo without failing.
    expect(sessions).toContain('demo');
  });

  describe.each(sessions)('%s', (name) => {
    const events = readEvents(name);
    const want = readState(name);

    it('folds to the golden projection', () => {
      expect(wire(fold(events))).toEqual(want);
    });

    it('gives the same state one event at a time, never changing the input', () => {
      let s = emptyState();
      // Serialising the whole state per event is slow on the long sessions: check every 50th there.
      const every = events.length > 300 ? 50 : 1;
      events.forEach((e, i) => {
        const before = i % every === 0 ? JSON.stringify(s) : '';
        const next = applyAllOne(s, e);
        if (before !== '') expect(JSON.stringify(s)).toBe(before);
        s = next;
      });
      expect(wire(s)).toEqual(want);
    });

    it('is unchanged by a restart from a snapshot taken part way', () => {
      // A reducer resynchronised from /v1/state must go on exactly as one that never stopped.
      for (const at of new Set([1, Math.floor(events.length / 3), Math.floor(events.length / 2), events.length - 1])) {
        if (at < 1 || at >= events.length) continue;
        const snapshot = hydrate(JSON.parse(JSON.stringify(fold(events.slice(0, at)))));
        expect(wire(applyAll(snapshot, events.slice(at)))).toEqual(want);
      }
    });

    it('hydrates its own golden state back to the same document', () => {
      expect(wire(hydrate(want))).toEqual(want);
    });
  });

  it('fails when one golden value differs', () => {
    const events = readEvents('single-agent');
    const want = readState('single-agent') as { agents: { main: { runs: number } } };
    expect(wire(fold(events))).toEqual(want);
    const altered = structuredClone(want);
    altered.agents.main.runs += 1;
    expect(() => expect(wire(fold(events))).toEqual(altered)).toThrow();
  });
});

const applyAllOne = (s: State, e: CrewEvent): State => applyAll(s, [e]);
