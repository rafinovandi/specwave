// What the e2e configs record (FR-84, change speed-up-browser-checks).
//
// One rule for all 16 web/e2e/playwright.*.config.ts files and for the
// step() fixture in ./fixtures.ts:
//
//   SW_E2E_RECORD=full|failure  wins when it holds one of those two values;
//   otherwise CI set (non-empty) means "failure", unset means "full".
//
// "full" is what the configs recorded before: a full-page screenshot for
// every test and every step, video and trace kept for a failed test.
// "failure" records a full-page screenshot only for a failed test, no video
// and no trace, and step() attaches a screenshot only for a step that threw.
// In CI a failed test is re-run alone with SW_E2E_RECORD=full by
// web/scripts/e2e-shard.mjs, so the report still has video and trace;
// retries stay 0 and the re-run never changes the verdict.
import type { PlaywrightWorkerOptions } from '@playwright/test';

export type RecordingMode = 'full' | 'failure';

export type RecordingEnv = Readonly<Record<string, string | undefined>>;

export type RecordingUse = Pick<PlaywrightWorkerOptions, 'screenshot' | 'video' | 'trace'>;

/** The recording mode for this process: SW_E2E_RECORD when valid, else failure in CI, else full. */
export function recordingMode(env: RecordingEnv = process.env): RecordingMode {
  const forced = env['SW_E2E_RECORD'];
  if (forced === 'full' || forced === 'failure') return forced;
  return env['CI'] ? 'failure' : 'full';
}

/** The `use` fragment of a config: spread it into `use` with `...recording()`. */
export function recording(env: RecordingEnv = process.env): RecordingUse {
  if (recordingMode(env) === 'full') {
    return {
      screenshot: { mode: 'on', fullPage: true },
      video: 'retain-on-failure',
      trace: 'retain-on-failure',
    };
  }
  return {
    screenshot: { mode: 'only-on-failure', fullPage: true },
    video: 'off',
    trace: 'off',
  };
}
