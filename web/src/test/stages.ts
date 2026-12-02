// Fixtures for the stage pipeline and change switcher: changes with stage
// maps and activity, built by hand.
import { newDict } from '../state/store';
import type { Change, StageStatus } from '../state/types';
import { change } from './crew';

/** A change whose stages are `done` up to (not including) `at`, then `at` is `status`, the rest absent (queued). */
export function changeAt(id: string, at: string | null, status: StageStatus, over: Partial<Change> = {}): Change {
  const order = ['explore', 'propose', 'specs', 'design', 'tasks', 'apply', 'verify', 'archive'];
  const stages = newDict<StageStatus>();
  for (const s of order) {
    if (s === at) {
      stages[s] = status;
      break;
    }
    stages[s] = 'done';
  }
  return change(id, { stages, ...over });
}

/** A change with exactly the stage statuses given; every other stage is unset (queued). */
export function withStages(id: string, stages: Record<string, StageStatus>, over: Partial<Change> = {}): Change {
  const d = newDict<StageStatus>();
  for (const k of Object.keys(stages)) d[k] = stages[k]!;
  return change(id, { stages: d, ...over });
}
