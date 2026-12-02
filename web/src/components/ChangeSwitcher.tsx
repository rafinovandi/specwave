import { useRef, useState } from 'preact/hooks';
import { formatNumber, t, useLang } from '../i18n';
import { liveStore } from '../state/live';
import { currentStage, listChanges, selection as dashboardSelection, stageStatus, useSelected, type ChangeEntry, type Selection } from '../state/selection';
import type { Store } from '../state/store';
import './pipeline.css';
import { EmptyState } from './EmptyState';
import { ChangesIcon } from './icons';
import { Region } from './Region';
import { StatusBadge } from './StatusBadge';
import { changeName } from './StagePipeline';

type Props = {
  /** Where the projection comes from; default is the dashboard's live store. */
  store?: Store;
  /** Where the user's pick is kept; default is the dashboard's selection. */
  source?: Selection;
};

/** Type-ahead keeps its letters this long. */
const TYPEAHEAD_MS = 600;

const nameOf = (e: ChangeEntry): string => (e.change === null ? t('crew.unassigned') : changeName(e.change));
const optionId = (id: string): string => `change-option-${id === '' ? '_unassigned' : id}`;

function Entry({ entry, selected, active }: { entry: ChangeEntry; selected: boolean; active: boolean }) {
  const change = entry.change;
  const stage = change === null ? null : currentStage(change);
  return (
    <li
      id={optionId(entry.id)}
      role="option"
      aria-selected={selected ? 'true' : 'false'}
      class={entry.archived ? 'sw-change sw-change--archived' : 'sw-change'}
      data-testid="change-option"
      data-change={entry.id}
      data-active={active ? 'true' : undefined}
    >
      <span class="sw-change__name">{nameOf(entry)}</span>
      {change !== null && (
        <span class="sw-change__meta">
          {stage !== null && <span class="sw-change__stage">{t(`stage.${stage}`)}</span>}
          <StatusBadge status={stage === null ? 'queued' : stageStatus(change, stage)} />
          {change.total_tasks > 0 && (
            <span>{t('switcher.tasks', { done: formatNumber(change.completed_tasks), total: formatNumber(change.total_tasks) })}</span>
          )}
        </span>
      )}
    </li>
  );
}

/**
 * Change switcher (FR-80): the OpenSpec changes of the session as a listbox,
 * newest activity first and archived ones last, each with its current stage
 * and task count, under the counts of active and archived changes. Arrow
 * keys, Home, and End move through it, Enter or Space selects, and typing a
 * name jumps to it. The pick scopes the stage pipeline, crew canvas, and
 * message stream (state/selection.ts); until the first pick the selection
 * follows activity. Names are text from OpenSpec, rendered as text nodes.
 */
export function ChangeSwitcher({ store = liveStore, source = dashboardSelection }: Props) {
  useLang();
  const title = t('switcher.title');
  const { state, id: selectedId, select } = useSelected(store, source);
  const entries = listChanges(state);
  const [cursor, setCursor] = useState<string | null>(null);
  const typed = useRef({ text: '', at: 0 });

  const known = entries.filter((e) => e.change !== null);
  const archived = known.filter((e) => e.archived).length;
  const activeId = cursor !== null && entries.some((e) => e.id === cursor) ? cursor : (selectedId ?? entries[0]?.id ?? '');

  const move = (id: string): void => {
    setCursor(id);
    document.getElementById(optionId(id))?.scrollIntoView?.({ block: 'nearest' });
  };

  const onKeyDown = (ev: KeyboardEvent): void => {
    if (ev.altKey || ev.ctrlKey || ev.metaKey) return;
    const at = entries.findIndex((e) => e.id === activeId);
    let next = -1;
    if (ev.key === 'ArrowDown') next = Math.min(at + 1, entries.length - 1);
    else if (ev.key === 'ArrowUp') next = Math.max(at - 1, 0);
    else if (ev.key === 'Home') next = 0;
    else if (ev.key === 'End') next = entries.length - 1;
    else if (ev.key === 'Enter' || ev.key === ' ') {
      ev.preventDefault();
      if (at >= 0) select(entries[at]!.id);
      return;
    } else if (ev.key.length === 1 && !ev.shiftKey) {
      // Type-ahead: letters typed in quick succession match the start of a name.
      const now = Date.now();
      const buf = now - typed.current.at > TYPEAHEAD_MS ? ev.key : typed.current.text + ev.key;
      typed.current = { text: buf, at: now };
      const lower = buf.toLowerCase();
      const same = [...lower].every((c) => c === lower[0]);
      // A repeated letter walks the names that start with it; a longer prefix searches from the current option.
      const want = same ? lower[0]! : lower;
      const from = same ? at + 1 : Math.max(at, 0);
      const hit = [...entries.slice(from), ...entries.slice(0, from)].find((e) => nameOf(e).toLowerCase().startsWith(want));
      if (hit !== undefined) {
        ev.preventDefault();
        move(hit.id);
      }
      return;
    } else return;
    ev.preventDefault();
    if (next >= 0) move(entries[next]!.id);
  };

  return (
    <Region id="switcher" index="02" title={title} as="nav" className="sw-region--switcher">
      {entries.length === 0 ? (
        <EmptyState id="switcher" icon={<ChangesIcon />} title={t('switcher.empty')} hint={t('switcher.hint')} region={title} />
      ) : (
        <div class="sw-switcher">
          <p class="sw-switcher__counts" data-testid="change-counts">
            {t('switcher.counts', { active: known.length - archived, archived })}
          </p>
          <ul
            class="sw-changes"
            role="listbox"
            tabIndex={0}
            aria-label={t('switcher.list')}
            aria-activedescendant={optionId(activeId)}
            onKeyDown={onKeyDown}
            onBlur={() => setCursor(null)}
            onClick={(ev) => {
              const li = (ev.target as Element).closest('[data-change]');
              if (li !== null) {
                const id = li.getAttribute('data-change') ?? '';
                setCursor(id);
                select(id);
              }
            }}
          >
            {entries.map((e) => (
              <Entry key={e.id} entry={e} selected={e.id === selectedId} active={e.id === activeId} />
            ))}
          </ul>
        </div>
      )}
    </Region>
  );
}
