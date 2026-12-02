import { t } from '../i18n';
import { useObservable } from '../state/hooks';
import { pauseKey, pauseLifted } from '../state/steer';
import type { Agent, Note } from '../state/types';
import { displayStatus } from './crew-model';
import { Icon } from './icons';
import { StatusBadge } from './StatusBadge';

/** Note counts by state, in the order the card draws them. */
export function noteSummary(notes: readonly Note[]): { queued: number; last: Note | null } {
  let queued = 0;
  let last: Note | null = null;
  for (const n of notes) {
    if (n.status === 'queued') queued++;
    else last = n;
  }
  return { queued, last };
}

/**
 * What steering adds to an agent card (FR-6A, FR-6C, FR-85): the queued-note
 * count, the state of the latest settled note, a Paused badge when the pause
 * is not already the card's status, and the notice that a pause lifted by
 * itself. Every state is a word and an icon; nothing here is agent text.
 */
export function SteerCardBadges({ agent, session = '', lifted = pauseLifted }: { agent: Agent; session?: string; lifted?: typeof pauseLifted }) {
  const liftedIds = useObservable(lifted);
  const { queued, last } = noteSummary(agent.notes);
  const pausedExtra = agent.paused && displayStatus(agent) !== 'paused';
  const notice = !agent.paused && liftedIds.has(pauseKey(session, agent.id));
  if (queued === 0 && last === null && !pausedExtra && !notice) return null;
  return (
    <ul class="sw-agent__steer" aria-label={t('steer.card.notes')} data-testid="card-steer">
      {queued > 0 && (
        <li data-testid="card-notes-queued">
          <StatusBadge status="queued" count={queued} />
        </li>
      )}
      {last !== null && (
        <li data-testid="card-note-last">
          <StatusBadge status={last.status as 'delivered' | 'expired' | 'withdrawn'} />
        </li>
      )}
      {pausedExtra && (
        <li data-testid="card-paused">
          <StatusBadge status="paused" />
        </li>
      )}
      {notice && (
        <li class="sw-agent__lifted" data-testid="card-pause-lifted">
          <Icon>
            <path d="M5 12.5l4.5 4.5L19 7.5" />
          </Icon>
          <span>{t('steer.pauseLifted')}</span>
        </li>
      )}
    </ul>
  );
}
