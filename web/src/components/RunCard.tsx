import { fmt } from './format';
import { cardDescription, filesLabel } from './AgentCard';
import { accentOf, displayStatus, type Card } from './crew-model';
import { ContextMeter } from './ContextMeter';
import { t } from '../i18n';
import { StatusBadge } from './StatusBadge';

type Props = {
  card: Card;
  /** Name of the head card the run hangs under, for the description. */
  parentName: string;
  /** The run whose detail panel is open. */
  selected: boolean;
  /** The one card in the tab order (roving tabindex). */
  tabbable: boolean;
  /** `detail` is the click's count: 1 for a single click, 2 for the second of a double click, 0 for a keyboard or assistive-technology activation. */
  onOpen: (key: string, detail: number) => void;
  onFocusCard: (key: string) => void;
  setEl: (key: string, el: HTMLElement | null) => void;
};

/**
 * One run of a role beneath its head card (FR-32, ADR-077): "Run i · <type>",
 * the run's status as a word and an icon (a turning ring beside the icon while
 * running), its activity, the files it wrote, and its peak-context meter. A
 * run is a `treeitem` one level below the head, so ArrowRight from the head
 * reaches Run 1. It carries `data-run-agent`, not `data-agent-id`: the
 * hand-off spark still finds the head card. Agent strings are text nodes
 * (SEC-09).
 */
export function RunCard({ card, parentName, selected, tabbable, onOpen, onFocusCard, setEl }: Props) {
  const a = card.agent;
  const status = displayStatus(a);
  const descId = `agent-${card.key}-desc`;
  const accent = accentOf(a.type, false);
  const files = a.files.length;
  return (
    <>
      <div
        class={`sw-run sw-agent--${accent}${selected ? ' sw-run--selected' : ''}`}
        role="treeitem"
        tabindex={tabbable ? 0 : -1}
        aria-level={card.depth + 1}
        aria-posinset={card.posinset}
        aria-setsize={card.setsize}
        aria-selected={selected ? 'true' : 'false'}
        aria-describedby={descId}
        data-testid="run-card"
        data-key={card.key}
        data-run-agent={a.id}
        data-run-index={card.runIndex}
        data-status={status}
        ref={(el: HTMLElement | null) => setEl(card.key, el)}
        onClick={(e) => onOpen(card.key, e.detail)}
        onFocus={() => onFocusCard(card.key)}
      >
        <div class="sw-run__top">
          <span class="sw-agent__mark sw-agent__mark--sm" aria-hidden="true">
            <i />
            <i />
            <i />
            <i />
            <i />
            <i />
          </span>
          <div class="sw-run__name" data-testid="run-name">
            {fmt('card.runLabel', { n: card.runIndex, type: a.type !== '' ? a.type : a.id })}
          </div>
          <StatusBadge status={status} spin />
        </div>
        <p class={a.activity === '' ? 'sw-run__act sw-run__act--none' : 'sw-run__act'} data-testid="run-activity">
          {a.activity === '' ? t('card.noActivity') : a.activity}
        </p>
        {files > 0 && (
          <p class="sw-agent__facts" data-testid="run-files">
            <span>{filesLabel(files)}</span>
          </p>
        )}
        <ContextMeter peak={a.peak_context} window={a.context_window} />
      </div>
      <span id={descId} class="sw-vh">
        {cardDescription(card, parentName)}
      </span>
    </>
  );
}
