import { t, useLang } from '../i18n';
import { useObservable } from '../state/hooks';
import type { Observable } from '../state/observable';
import { dashboardView, type DashboardView } from '../state/view';
import { BoardIcon, CrewIcon } from './icons';

/**
 * The header's view switch (FR-76): one button between the crew view and the
 * board of all changes. Its accessible name carries the current view as a
 * word, as the theme and language switches do ("View: Crew"); a click, Enter,
 * or Space shows the other one. Nothing is stored.
 */
export function ViewToggle({ view = dashboardView }: { view?: Observable<DashboardView> }) {
  useLang();
  const current = useObservable(view);
  const next: DashboardView = current === 'crew' ? 'board' : 'crew';
  return (
    <button type="button" class="sw-btn sw-view" data-testid="view-toggle" data-view={current} onClick={() => view.set(next)}>
      {current === 'crew' ? <CrewIcon /> : <BoardIcon />}
      <span class="sw-view__label">{t('view.label')}:</span> <span class="sw-view__value">{t(current === 'crew' ? 'view.crew' : 'view.board')}</span>
    </button>
  );
}
