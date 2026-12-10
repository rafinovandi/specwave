import { t, tn, type MessageKey } from '../i18n';
import { accentOf, displayStatus, type Card, type Link } from './crew-model';
import { MAX_FILES_PER_AGENT } from '../state/store';
import type { Change } from '../state/types';
import { ContextMeter } from './ContextMeter';
import { fmt } from './format';
import { SteerCardBadges } from './SteerCardBadges';
import { kindWord } from './messageText';
import { StatusBadge } from './StatusBadge';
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
  if (card.runOf !== null) return fmt('crew.desc.run', { level: card.depth + 1, parent: parentName });
  if (card.isRoot) return t('crew.desc.root');
  if (card.parent === null) return t('crew.desc.orphan');
  return `${fmt('crew.desc.child', { level: card.depth + 1, parent: parentName })}, ${linkWord(card.link)}`;
}

/** How many code points of the last message a card shows; the detail panel has the whole body. */
export const LAST_MESSAGE_CODE_POINTS = 140;

const ELLIPSIS = '\u2026';
const ARROW = '\u21B3';

/** The newest message to an agent, as the card footer shows it: the sender's name, the kind, and the body as sent. */
export interface LastMessage {
  from: string;
  kind: string;
  text: string;
}

/** A body cut to 140 code points (never inside a surrogate pair), with an ellipsis when cut. */
export function cutBody(text: string): string {
  const points = Array.from(text);
  return points.length <= LAST_MESSAGE_CODE_POINTS ? text : points.slice(0, LAST_MESSAGE_CODE_POINTS).join('') + ELLIPSIS;
}

/** "N files", or "64+ files" when the agent's list is full (it holds at most 64, ADR-077). */
export function filesLabel(n: number): string {
  return n >= MAX_FILES_PER_AGENT ? fmt('card.filesFull', { n: MAX_FILES_PER_AGENT }) : tn('card.files', n);
}

type Props = {
  card: Card;
  /** Name of the parent card, for the description. */
  parentName: string;
  /** The card whose detail panel is open. */
  selected: boolean;
  /** The one card in the tab order (roving tabindex). */
  tabbable: boolean;
  /** `detail` is the click's count: 1 for a single click, 2 for the second of a double click, 0 for a keyboard or assistive-technology activation. */
  onOpen: (key: string, detail: number) => void;
  onFocusCard: (key: string) => void;
  setEl: (key: string, el: HTMLElement | null) => void;
  /** The session the card belongs to (the pause-lifted notice is per session). */
  session?: string;
  /** The agent's change, for the task progress the OpenSpec CLI reported; omitted for the orchestrator and Unassigned agents. */
  change?: Change | undefined;
  /** The newest message to the agent, for the footer; omitted when there is none. */
  last?: LastMessage | undefined;
};

/**
 * One agent, or the head of a run group of a role (FR-30, FR-32): type and run
 * count, model when known, status as a word and an icon (a turning ring beside
 * the icon while running), current activity ("Run i of n:" first on a head),
 * the files written and the change's task progress, the worktree (FR-75), the
 * peak-context meter, and the newest message to the agent. The runs of a group
 * are `RunCard`s beneath it. A card is a `treeitem` of the crew tree. Every
 * agent string (type, model, activity, path, branch, message) is a text node
 * (SEC-09).
 */
export function AgentCard({ card, parentName, selected, tabbable, onOpen, onFocusCard, setEl, session = '', change, last }: Props) {
  const a = card.agent;
  const name = cardName(card);
  const status = displayStatus(a);
  const descId = `agent-${card.key}-desc`;
  const accent = accentOf(a.type, card.isRoot);
  const files = a.files.length;
  const tasks = change !== undefined && !card.isRoot && change.total_tasks > 0 ? change : undefined;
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
        onClick={(e) => onOpen(card.key, e.detail)}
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
            <div class="sw-agent__name">
              {name}
              {card.runs > 1 && (
                <>
                  {' '}
                  <span class="sw-agent__nruns" data-testid="agent-runs">
                    {fmt('card.nameRuns', { runs: tn('card.runs', card.runs) })}
                  </span>
                </>
              )}
            </div>
            {a.model !== '' && <div class="sw-agent__meta">{modelLabel(a.model)}</div>}
          </div>
        </div>
        <div class="sw-agent__state">
          <StatusBadge status={status} spin />
        </div>
        {card.workflow === null && <SteerCardBadges agent={a} session={session} />}
        <p class={a.activity === '' ? 'sw-agent__act sw-agent__act--none' : 'sw-agent__act'} data-testid="agent-activity">
          {card.latestRun > 0 && (
            <>
              <span class="sw-agent__runof" data-testid="agent-run-of">
                {fmt('card.runOf', { i: card.latestRun, n: card.members.length })}
              </span>{' '}
            </>
          )}
          {a.activity === '' ? t('card.noActivity') : a.activity}
        </p>
        {(files > 0 || tasks !== undefined) && (
          <p class="sw-agent__facts" data-testid="agent-facts">
            {files > 0 && <span data-testid="agent-files">{filesLabel(files)}</span>}
            {tasks !== undefined && (
              <span data-testid="agent-change-tasks">{fmt('card.changeTasks', { done: tasks.completed_tasks, total: tasks.total_tasks })}</span>
            )}
          </p>
        )}
        <CardWorktrees agent={a} members={card.members} />
        <ContextMeter peak={a.peak_context} window={a.context_window} />
        {last !== undefined && (
          <p class="sw-agent__last" data-testid="agent-last-message">
            <span class="sw-agent__arrow" aria-hidden="true">
              {ARROW}
            </span>{' '}
            {last.text === '' ? (
              <span class="sw-agent__lastfrom">{fmt('card.lastMessageKind', { from: last.from, kind: kindWord(last.kind) })}</span>
            ) : (
              <>
                <span class="sw-agent__lastfrom">{fmt('card.lastMessage', { from: last.from })}</span>
                <span class="sw-agent__lasttext">{cutBody(last.text)}</span>
              </>
            )}
          </p>
        )}
      </div>
      <span id={descId} class="sw-vh">
        {cardDescription(card, parentName)}
      </span>
    </>
  );
}
