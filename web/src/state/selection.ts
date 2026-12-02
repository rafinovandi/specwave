// The selected change as a hook (FR-80, change add-stage-pipeline-ui). The model
// itself, which is pure, lives in scope.ts; this file adds the dashboard's one
// selection and the hook that reads it, and re-exports the model.
import { useEffect, useMemo } from 'preact/hooks';
import { useObservable, useStoreState } from './hooks';
import { liveStore } from './live';
import { createSelection, isSelectable, resolveSelection, type Selection } from './scope';
import type { Store } from './store';
import type { State } from './types';

export * from './scope';

/** The dashboard's selection, shared by every view. */
export const selection: Selection = createSelection();

export interface Selected {
  /** The projection this selection was resolved against. */
  state: State;
  /** The selected change id ("" is Unassigned), or null when no change is known. */
  id: string | null;
  /** True once the user has picked, so activity no longer moves it. */
  pinned: boolean;
  select(id: string): void;
}

/**
 * The selected change for a component. A pin on a change that has gone from
 * the projection is cleared, so the selection returns to following activity.
 */
export function useSelected(store: Store = liveStore, source: Selection = selection): Selected {
  const state = useStoreState(store);
  const pin = useObservable(source.pinned);
  const id = useMemo(() => resolveSelection(state, pin), [state.changes, state.agents, state.messages, state.requests, pin]);
  const stale = pin !== null && !isSelectable(state, pin);
  useEffect(() => {
    if (stale) source.follow();
  }, [stale, source]);
  return { state, id, pinned: pin !== null && !stale, select: source.select };
}
