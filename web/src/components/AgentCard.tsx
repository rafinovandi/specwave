import { t, tn, type MessageKey } from '../i18n';
import { accentOf, displayStatus, type Card, type Link } from './crew-model';
import { ContextMeter } from './ContextMeter';
import { fmt } from './format';
import { SteerCardBadges } from './SteerCardBadges';
import { StatusBadge, type BadgeStatus } from './StatusBadge';
import { modelLabel } from './model-label';
import { CardWorktrees } from './WorktreeLabel';

/**
 * The name a card goes by: "Orchestrator" for `main`, else the agent type (the id when it has none);
 * a workflow run card goes by the workflow's name (its run id when it has none).
 */
export function cardName(card: Card): string {
  if (card.workflow !== null) return card.workflow.name !== '' ? card.workflow.name : card.workflow.run_id;
  return card.isRoot ? t('crew.orchestrator') : card.agent.type !== '' ? card.agent.type : card.agent.id;
}

const LINK_KEYS: Record<Link, MessageKey> = {
  explicit: 'crew.link.explicit',
  inferred: 'crew.link.inferred',
  unknown: 'crew.link.unknown',
};

/** How a parent link reads: "link confirmed", "link inferred", or "parent unknown" (FR-31). */
export function linkWord(link: Link): string {
  return t(LINK_KEYS[link]);
}

/** What a screen reader hears after the name: the level, the parent, and whether the link is confirmed (FR-84). */
export function cardDescription(card: Card, parentName: string): string {
  if (card.isRoot) return t('crew.desc.root');
  if (card.parent === null) return t('crew.desc.orphan');
  return `${fmt('crew.desc.child', { level: card.depth + 1, parent: parentName })}, ${linkWord(card.link)}`;
}

type Props = {
  card: Card;
  /** Name of the parent card, for the description. */
  parentName: string;
  /** The card whose detail panel is open. */
  selected: boolean;
  /** The one card in the tab order (roving tabindex). */
  tabbable: boolean;
  onOpen: (key: string) => void;
  onFocusCard: (key: string) => void;
  setEl: (key: string, el: HTMLElement | null) => void;
  /** The session the card belongs to (the pause-lifted notice is per session). */
  session?: string;
};

/** Status counts for a run group, in the order the badges are drawn. */
function memberCounts(card: Card): [BadgeStatus, number][] {
  const counts = new Map<BadgeStatus, number>();
  for (const m of card.members) counts.set(displayStatus(m), (counts.get(displayStatus(m)) ?? 0) + 1);
  return [...counts.entries()];
}

/**
 * One agent, or one run group of a role (FR-30, FR-32): type, model when
 * known, status as a word and an icon, current activity, the worktree (FR-75;
 * one per run when a group's runs work in different worktrees), a run count,
 * and the peak-context meter. A card is a `treeitem` of the crew
 * tree. Every agent string (type, model, activity, path, branch) is a text
 * node (SEC-09).
 */
export function AgentCard({ card, parentName, selected, tabbable, onOpen, onFocusCard, setEl, session = '' }: Props) {
  const a = card.agent;
  const name = cardName(card);
  const status = displayStatus(a);
  const descId = `agent-${card.key}-desc`;
  const accent = accentOf(a.type, card.isRoot);
  // The accessible name is the card's own text (name from content): the visible words are in it, so a
  // voice-control user can say what they read (WCAG 2.5.3). The level and parent follow as its description,
  // kept outside the card so they are not read twice.
  return (
    <>
      <div
        class={`sw-agent sw-agent--${accent}${selected ? ' sw-agent--selected' : ''}`}
        role="treeitem"
        tabindex={tabbable ? 0 : -1}
        aria-level={card.depth + 1}
        aria-posinset={card.posinset}
        aria-setsize={card.setsize}
        aria-selected={selected ? 'true' : 'false'}
        aria-describedby={descId}
        data-testid="agent-card"
        data-key={card.key}
        data-agent={a.id}
        data-agent-id={a.id}
        data-agent-members={card.members.length > 1 ? JSON.stringify(card.members.map((m) => m.id)) : undefined}
        data-status={status}
        ref={(el: HTMLElement | null) => setEl(card.key, el)}
        onClick={() => onOpen(card.key)}
        onFocus={() => onFocusCard(card.key)}
      >
        <div class="sw-agent__top">
          <span class="sw-agent__mark" aria-hidden="true">
            <i />
            <i />
            <i />
            <i />
            <i />
            <i />
          </span>
          <div class="sw-agent__id">
            <div class="sw-agent__name">{name}</div>
            {a.model !== '' && <div class="sw-agent__meta">{modelLabel(a.model)}</div>}
          </div>
        </div>
        <div class="sw-agent__state">
          <StatusBadge status={status} />
        </div>
        {card.workflow === null && <SteerCardBadges agent={a} session={session} />}
        {card.members.length > 1 && (
          <ul class="sw-agent__members" aria-label={t('card.members')}>
            {memberCounts(card).map(([s, n]) => (
              <li key={s}>
                <StatusBadge status={s} count={n} />
              </li>
            ))}
          </ul>
        )}
        <p class={a.activity === '' ? 'sw-agent__act sw-agent__act--none' : 'sw-agent__act'} data-testid="agent-activity">
          {a.activity === '' ? t('card.noActivity') : a.activity}
        </p>
        <CardWorktrees agent={a} members={card.members} />
        <ContextMeter peak={a.peak_context} window={a.context_window} />
        {card.runs > 1 && (
          <div class="sw-agent__foot">
            <b data-testid="agent-runs">{tn('card.runs', card.runs)}</b>
          </div>
        )}
      </div>
      <span id={descId} class="sw-vh">
        {cardDescription(card, parentName)}
      </span>
    </>
  );
}
