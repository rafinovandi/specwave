// Test helpers for the shared golden set in testdata/sessions (README.md there).
import { existsSync } from 'node:fs';
import { join } from 'node:path';

/** The golden set, from web/src/{state,components}. */
export const SESSIONS_DIR = join(import.meta.dirname, '../../../testdata/sessions');

export const EVENTS = '.events.jsonl';

/**
 * The expected projection of the golden session `name`: `<name>.state.json`,
 * or `<name>.expected.json` for the bundled demo session, whose bytes the
 * install matrix also compares (FR-73, TRD §11, add-demo-session). Null when
 * the session has neither; the Go tests insist on exactly one.
 */
export function expectedStatePath(name: string, dir: string = SESSIONS_DIR): string | null {
  for (const suffix of ['.expected.json', '.state.json']) {
    const p = join(dir, name + suffix);
    if (existsSync(p)) return p;
  }
  return null;
}
