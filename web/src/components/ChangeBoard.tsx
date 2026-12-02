import { useEffect, useMemo, useRef, useState } from 'preact/hooks';
import { formatNumber, t, useLang, type MessageKey } from '../i18n';
import { useObservable, useStoreState } from '../state/hooks';
import { groupByLane, LANES, runningAgents, type LaneId, type Lanes } from '../state/lanes';
import { liveStore } from '../state/live';
import type { Observable } from '../state/observable';
import { selection as dashboardSelection, type Selection } from '../state/selection';
import type { Store } from '../state/store';
import { dashboardView, requestCrewFocus, type DashboardView } from '../state/view';
import './board.css';
import { ChangeCard } from './ChangeCard';
import { EmptyState } from './EmptyState';
import { BoardIcon, ChevronIcon } from './icons';
import { Region } from './Region';
import { changeName } from './StagePipeline';

type Props = {
  /** Where the projection comes from; default is the dashboard's live store. */
  store?: Store;
  /** Where a card's pick is kept; default is the dashboard's selection. */
  source?: Selection;
  /** Which view is shown; default is the dashboard's. */
  view?: Observable<DashboardView>;
};

/** An archived lane with more cards than this starts collapsed. */
export const ARCHIVED_COLLAPSE_OVER = 10;

/** At most this many lane moves are announced at once, so a burst does not flood a screen reader. */
const MAX_ANNOUNCED = 3;

const laneName = (lane: LaneId): string => t(`board.lane.${lane}` satisfies MessageKey);

interface Moved {
  id: string;
  lane: LaneId;
}

/**
 * The `aria-live` fallback for lane moves (NFR-09): a change that is now in a
 * different lane than the last render is announced as text. A change that
 * first appears, or leaves, is not a move. `moved` marks the cards for the
 * brief highlight, which the global reduced-motion rule turns off.
 */
function useLaneMoves(lanes: Lanes): Moved[] {
  const seen = useRef<Map<string, LaneId> | null>(null);
  const [moved, setMoved] = useState<Moved[]>([]);
  useEffect(() => {
    const now = new Map<string, LaneId>();
    for (const lane of LANES) for (const e of lanes[lane]) now.set(e.id, lane);
    const before = seen.current;
    seen.current = now;
    if (before === null) return;
    const changed: Moved[] = [];
    for (const [id, lane] of now) {
      const was = before.get(id);
      if (was !== undefined && was !== lane) changed.push({ id, lane });
    }
    if (changed.length > 0) setMoved(changed);
  }, [lanes]);
  return moved;
}

function Lane({
  lane,
  lanes,
  state,
  movedIds,
  onOpen,
}: {
  lane: LaneId;
  lanes: Lanes;
  state: ReturnType<typeof useStoreState>;
  movedIds: Set<string>;
  onOpen: (id: string) => void;
}) {
  const entries = lanes[lane];
  const count = entries.length;
  const collapsible = lane === 'archived' && count > ARCHIVED_COLLAPSE_OVER;
  const [open, setOpen] = useState(false);
  const shown = !collapsible || open;
  const headId = `board-lane-${lane}-title`;
  const listId = `board-lane-${lane}-list`;
  return (
    <section class="sw-lane" aria-labelledby={headId} data-testid="board-lane" data-lane={lane}>
      <h3 class="sw-lane__title" id={headId}>
        <span class="sw-lane__name">{laneName(lane)}</span>{' '}
        <span class="sw-lane__count" data-testid="lane-count">
          ({formatNumber(count)})
        </span>
      </h3>
      {collapsible && (
        <button
          type="button"
          class="sw-btn sw-lane__toggle"
          aria-expanded={open ? 'true' : 'false'}
          aria-controls={listId}
          data-testid="lane-toggle"
          onClick={() => setOpen((v) => !v)}
        >
          <ChevronIcon />
          <span>{t(open ? 'board.archived.hide' : 'board.archived.show', { count: formatNumber(count) })}</span>
        </button>
      )}
      {count === 0 && <p class="sw-lane__empty">{t('board.laneEmpty')}</p>}
      {count > 0 && shown && (
        <ul class="sw-lane__list" id={listId}>
          {entries.map((e) => (
            <li key={e.id} class="sw-lane__item">
              <ChangeCard change={e.change!} agents={runningAgents(state, e.id)} moved={movedIds.has(e.id)} onOpen={onOpen} />
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

/**
 * Change board (FR-74, FR-76, FR-80): every change of the session in four
 * lanes by phase, from the reconciled CLI data in the projection. The board
 * view shows the lanes with a card per change; Enter on a card makes it the
 * selected change and opens the crew view. In the crew view the region stays
 * in place as a one-line count per lane, so the page keeps its regions and the
 * counts stay in sight. A lane move is announced in a polite live region.
 * Everything shown is text from OpenSpec, rendered as text nodes only (SEC-09).
 */
export function ChangeBoard({ store = liveStore, source = dashboardSelection, view = dashboardView }: Props) {
  useLang();
  const title = t('board.title');
  const state = useStoreState(store);
  const mode = useObservable(view);
  const lanes = useMemo(() => groupByLane(state), [state.changes, state.agents, state.messages, state.requests]);
  const total = LANES.reduce((n, l) => n + lanes[l].length, 0);
  const moved = useLaneMoves(lanes);
  const movedIds = useMemo(() => new Set(moved.map((m) => m.id)), [moved]);

  const open = (id: string): void => {
    source.select(id);
    requestCrewFocus();
    view.set('crew');
  };

  const announcement = moved
    .filter((m) => state.changes[m.id] !== undefined)
    .slice(-MAX_ANNOUNCED)
    .map((m) => t('board.announce', { name: changeName(state.changes[m.id]!), lane: laneName(m.lane) }))
    .join('. ');

  return (
    <Region id="board" index="03" title={title} className="sw-region--board">
      {total === 0 ? (
        <EmptyState id="board" icon={<BoardIcon />} title={t('board.empty')} hint={t('board.hint')} region={title} />
      ) : mode === 'board' ? (
        <div class="sw-lanes" data-testid="change-board" role="group" aria-label={t('board.lanes')}>
          {LANES.map((lane) => (
            <Lane key={lane} lane={lane} lanes={lanes} state={state} movedIds={movedIds} onOpen={open} />
          ))}
        </div>
      ) : (
        <ul class="sw-lanestrip" data-testid="lane-summary" aria-label={t('board.summary')}>
          {LANES.map((lane) => (
            <li key={lane} class="sw-lanestrip__item" data-lane={lane}>
              <span class="sw-lanestrip__name">{laneName(lane)}</span>
              <span class="sw-lanestrip__count" data-testid="lane-count">
                {formatNumber(lanes[lane].length)}
              </span>
            </li>
          ))}
        </ul>
      )}
      <div class="sw-vh" role="status" aria-atomic="true" data-testid="board-announce">
        {announcement}
      </div>
    </Region>
  );
}
