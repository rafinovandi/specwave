import { formatNumber, t, tn, useLang } from '../i18n';
import { currentStage, stageStatus } from '../state/selection';
import type { Change } from '../state/types';
import { StatusBadge } from './StatusBadge';

type Props = {
  change: Change;
  /** Agents of this change that are running now. */
  agents: number;
  /** True for the card of a change that has just moved lane (a brief highlight, never under reduced motion). */
  moved?: boolean;
  /** Called with the change id on click, Enter, or Space (a native button). */
  onOpen: (id: string) => void;
};

/**
 * One change on the board (FR-74): its id, the title beside it when OpenSpec
 * gave one, the current stage as a word and an icon, task progress as text
 * with a bar, and the running agent count. The card is a native button, so
 * Enter and Space open the change's crew view. Id and title are text from
 * OpenSpec, rendered as text nodes only (SEC-09). The bar is decorative; the
 * text carries the numbers.
 */
export function ChangeCard({ change, agents, moved = false, onOpen }: Props) {
  useLang();
  const stage = currentStage(change);
  const done = change.completed_tasks;
  const total = change.total_tasks;
  const pct = total > 0 ? Math.max(0, Math.min(100, Math.round((done / total) * 100))) : 0;
  const hasTitle = change.title !== '' && change.title !== change.id;
  return (
    <button
      type="button"
      class="sw-card"
      data-testid="change-card"
      data-change={change.id}
      data-moved={moved ? 'true' : undefined}
      onClick={() => onOpen(change.id)}
    >
      <span class="sw-card__id" data-testid="card-id">
        {change.id}
      </span>
      {hasTitle && (
        <span class="sw-card__title" data-testid="card-title">
          {change.title}
        </span>
      )}
      <span class="sw-card__stage" data-testid="card-stage">
        {stage !== null && <span class="sw-card__stage-name">{t(`stage.${stage}`)}</span>}
        <StatusBadge status={stage === null ? 'queued' : stageStatus(change, stage)} />
      </span>
      {total > 0 ? (
        <span class="sw-card__progress" data-testid="card-progress">
          <span class="sw-card__bar" aria-hidden="true">
            <span class="sw-card__fill" style={{ width: `${pct}%` }} />
          </span>
          <span class="sw-card__tasks">
            {t('board.card.progress', { done: formatNumber(done), total: formatNumber(total) })} <span class="sw-card__unit">{t('board.card.tasks')}</span>
          </span>
        </span>
      ) : (
        <span class="sw-card__progress sw-card__progress--none" data-testid="card-progress">
          {t('board.card.noTasks')}
        </span>
      )}
      <span class="sw-card__agents" data-testid="card-agents">
        {tn('board.card.agents', agents, { n: formatNumber(agents) })}
      </span>
    </button>
  );
}
