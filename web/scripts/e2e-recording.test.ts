// FR-84 (change speed-up-browser-checks): the e2e recording rule.
// Spec release-artifacts, requirements "CI records artifacts only on failure"
// and "Local runs record as before".
import { describe, expect, it } from 'vitest';
import { recording, recordingMode } from '../e2e/support/recording';

const FULL = {
  screenshot: { mode: 'on', fullPage: true },
  video: 'retain-on-failure',
  trace: 'retain-on-failure',
};
const FAILURE = {
  screenshot: { mode: 'only-on-failure', fullPage: true },
  video: 'off',
  trace: 'off',
};

describe('recordingMode and recording (FR-84)', () => {
  it('records as before outside CI (Local run records as today)', () => {
    expect(recordingMode({})).toBe('full');
    expect(recording({})).toEqual(FULL);
  });

  it('treats an empty CI as unset', () => {
    expect(recordingMode({ CI: '' })).toBe('full');
  });

  it('records only failures in CI (CI run with no failure)', () => {
    expect(recordingMode({ CI: 'true' })).toBe('failure');
    expect(recording({ CI: 'true' })).toEqual(FAILURE);
    expect(recordingMode({ CI: '1' })).toBe('failure');
  });

  it('SW_E2E_RECORD=full wins inside CI (Forced full recording in CI)', () => {
    expect(recordingMode({ CI: 'true', SW_E2E_RECORD: 'full' })).toBe('full');
    expect(recording({ CI: 'true', SW_E2E_RECORD: 'full' })).toEqual(FULL);
  });

  it('SW_E2E_RECORD=failure wins outside CI', () => {
    expect(recordingMode({ SW_E2E_RECORD: 'failure' })).toBe('failure');
    expect(recording({ SW_E2E_RECORD: 'failure' })).toEqual(FAILURE);
  });

  it('an invalid SW_E2E_RECORD falls back to the CI rule', () => {
    for (const bad of ['', 'FULL', 'on', 'retain-on-failure', ' full']) {
      expect(recordingMode({ SW_E2E_RECORD: bad })).toBe('full');
      expect(recordingMode({ SW_E2E_RECORD: bad, CI: 'true' })).toBe('failure');
    }
  });

  it('never records video or trace in failure mode and never retries', () => {
    const use = recording({ CI: 'true' });
    expect(use.video).toBe('off');
    expect(use.trace).toBe('off');
    expect(Object.keys(use).sort()).toEqual(['screenshot', 'trace', 'video']);
  });
});
