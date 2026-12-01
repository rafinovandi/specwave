import { t, tn } from '../i18n';
import { cardStatus, type Card } from './crew-model';
import { fmt } from './format';
import { StatusBadge } from './StatusBadge';
import { cardName } from './AgentCard';

type Props = {
  card: Card;
  /** Name of the card the run hangs under, for the description. */
  parentName: string;
  /** Whether the run's member cards are shown. */
  expanded: boolean;
  /** The one card in the tab order (roving tabindex). */
  tabbable: boolean;
  onToggle: (key: string) => void;
  onFocusCard: (key: string) => void;
  setEl: (key: string, el: HTMLElement | null) => void;
};

/**
 * One workflow run (FR-36, FR-37): the workflow's name, its status as a word
 * and an icon (FR-85), how many agents it has, and its error when it failed.
 * Its member agent cards sit beneath it in the crew tree; Enter, Space or a
 * click shows or hides them (the card keeps focus). The name, summary and
 * error are agent-supplied text and are rendered as text nodes only (SEC-09).
 */
export function WorkflowCard({ card, parentName, expanded, tabbable, onToggle, onFocusCard, setEl }: Props) {
  const w = card.workflow!;
  const status = cardStatus(card);
  const descId = `agent-${card.key}-desc`;
  const n = card.members.length;
  return (
    <>
      <div
        class="sw-agent sw-agent--slate sw-wfrun"
        role="treeitem"
        tabindex={tabbable ? 0 : -1}
        aria-level={card.depth + 1}
        aria-posinset={card.posinset}
        aria-setsize={card.setsize}
        aria-expanded={expanded ? 'true' : 'false'}
        aria-selected="false"
        aria-describedby={descId}
        data-testid="workflow-card"
        data-key={card.key}
        data-run={w.run_id}
        data-status={status}
        ref={(el: HTMLElement | null) => setEl(card.key, el)}
        onClick={() => onToggle(card.key)}
        onFocus={() => onFocusCard(card.key)}
      >
        <div class="sw-agent__top">
          <span class="sw-wfrun__mark" aria-hidden="true">
            <i />
            <i />
            <i />
          </span>
          <div class="sw-agent__id">
            <div class="sw-agent__meta">{t('workflow.label')}</div>
            <div class="sw-agent__name" data-testid="workflow-name">
              {cardName(card)}
            </div>
          </div>
        </div>
        <div class="sw-agent__state">
          <StatusBadge status={status} />
        </div>
        {w.summary !== '' && <p class="sw-agent__act">{w.summary}</p>}
        {w.status === 'failed' && w.error !== '' && (
          <p class="sw-agent__act sw-wfrun__error" data-testid="workflow-error">
            {w.error}
          </p>
        )}
        <div class="sw-agent__foot">
          <b data-testid="workflow-members">{tn('workflow.members', n)}</b>
        </div>
      </div>
      <span id={descId} class="sw-vh">
        {`${fmt('workflow.desc', { level: card.depth + 1, parent: parentName })}. ${t('workflow.toggle')}`}
      </span>
    </>
  );
}
