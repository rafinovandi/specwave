// Which of the dashboard's two views is shown (FR-76, change add-change-board):
// the crew view (pipeline, crew canvas, message stream) or the board of all
// changes. One page, one store: the header toggle and a change card flip this
// value and nothing else. It lives in browser memory only, never in the URL
// fragment (which carries the token) and never in storage.
import { createObservable, type Observable } from './observable';

export type DashboardView = 'crew' | 'board';

export const VIEWS: readonly DashboardView[] = ['crew', 'board'];

/** The shown view; the crew view is the start, as before the board existed. */
export const dashboardView: Observable<DashboardView> = createObservable<DashboardView>('crew');

// Opening a change from its card unmounts the card that had focus, so the
// crew view's first heading takes it (the keyboard user lands where the view
// starts). The flag is set by the opener and taken once by the shell.
let focusCrew = false;

/** Asks the shell to move focus to the crew view's first heading once it shows. */
export function requestCrewFocus(): void {
  focusCrew = true;
}

/** True once after a request; the caller then moves the focus. */
export function takeCrewFocus(): boolean {
  const asked = focusCrew;
  focusCrew = false;
  return asked;
}
