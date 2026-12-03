import { t, tn } from '../i18n';
import type { Agent } from '../state/types';
import { fmt } from './format';
import { Icon } from './icons';
import { shortenPath } from './worktreePath';
import './worktree.css';

/** A git worktree: two branches joining a trunk. Decorative; the words carry the meaning. */
const WorktreeIcon = () => (
  <Icon className="sw-worktree__icon">
    <circle cx="6" cy="5" r="2" fill="none" stroke="currentColor" stroke-width="1.8" />
    <circle cx="6" cy="19" r="2" fill="none" stroke="currentColor" stroke-width="1.8" />
    <circle cx="18" cy="7" r="2" fill="none" stroke="currentColor" stroke-width="1.8" />
    <path d="M6 7v10M18 9c0 5-6 4-12 8" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" />
  </Icon>
);

type WorktreeAgent = Pick<Agent, 'worktree' | 'branch' | 'worktree_removed'>;

/** What a screen reader hears: the full path, the branch when known, and "removed". */
export function worktreeName(a: WorktreeAgent): string {
  const parts = [fmt('worktree.path', { path: a.worktree })];
  if (a.branch !== '') parts.push(fmt('worktree.branch', { branch: a.branch }));
  if (a.worktree_removed) parts.push(t('worktree.removed'));
  return parts.join(', ');
}

/**
 * The worktree an agent works in, on its card (FR-75): the shortened path, the
 * branch when the harness reported one (never a placeholder), and the word
 * "removed" after a worktree.remove. The full path is in the accessible name
 * (a visually hidden text node, so keyboard and screen-reader users get it
 * without hovering) and in the title. Path and branch are text nodes only
 * (SEC-09). Renders nothing when the agent has no worktree.
 */
export function WorktreeLabel({ agent }: { agent: WorktreeAgent }) {
  if (agent.worktree === '') return null;
  return (
    <div
      class={agent.worktree_removed ? 'sw-worktree sw-worktree--removed' : 'sw-worktree'}
      title={agent.worktree}
      data-testid="agent-worktree"
      data-removed={agent.worktree_removed ? 'true' : undefined}
    >
      <WorktreeIcon />
      <span class="sw-worktree__path" aria-hidden="true">
        {shortenPath(agent.worktree)}
      </span>
      {agent.branch !== '' && (
        <span class="sw-worktree__branch" aria-hidden="true" data-testid="agent-branch">
          {agent.branch}
        </span>
      )}
      {agent.worktree_removed && (
        <span class="sw-worktree__removed" aria-hidden="true">
          {t('worktree.removed')}
        </span>
      )}
      <span class="sw-vh">{worktreeName(agent)}</span>
    </div>
  );
}

/** How many member worktrees a run-group card lists before "+n more" (the detail panel lists all). */
export const MAX_CARD_WORKTREES = 6;

/**
 * The distinct worktrees of a card's agents, in member order: one entry per
 * path, branch, and removed mark, agents with no worktree left out.
 */
export function distinctWorktrees<A extends WorktreeAgent>(agents: readonly A[]): A[] {
  const seen = new Set<string>();
  const out: A[] = [];
  for (const a of agents) {
    if (a.worktree === '') continue;
    const key = `${a.worktree}\u0000${a.branch}\u0000${a.worktree_removed ? '1' : '0'}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push(a);
  }
  return out;
}

/**
 * The worktree part of a card (FR-75). A single agent, or a run group (FR-32)
 * whose runs share one worktree, gets one label. A run group whose runs work
 * in different worktrees lists each of them, so six parallel runs of one role
 * in six worktrees each show their own; past MAX_CARD_WORKTREES the rest is
 * counted as "+n more", and the detail panel lists every run's worktree.
 */
export function CardWorktrees({ agent, members }: { agent: WorktreeAgent; members: readonly WorktreeAgent[] }) {
  const list = members.length > 1 ? distinctWorktrees(members) : distinctWorktrees([agent]);
  if (list.length === 0) return null;
  if (list.length === 1) return <WorktreeLabel agent={list[0]!} />;
  const shown = list.slice(0, MAX_CARD_WORKTREES);
  const rest = list.length - shown.length;
  return (
    <ul class="sw-worktree-list" data-testid="agent-worktrees">
      {shown.map((m, i) => (
        <li key={i}>
          <WorktreeLabel agent={m} />
        </li>
      ))}
      {rest > 0 && (
        <li class="sw-worktree-list__more" data-testid="agent-worktrees-more">
          {tn('worktree.more', rest)}
        </li>
      )}
    </ul>
  );
}

/** The detail panel's value: the full path, the branch, and "removed", as text. */
export function WorktreeDetail({ agent, testId = 'detail-worktree' }: { agent: WorktreeAgent; testId?: string }) {
  return (
    <span class="sw-worktree-detail" data-testid={testId}>
      <span class="sw-worktree-detail__path">{agent.worktree}</span>
      {agent.branch !== '' && <span class="sw-worktree-detail__branch">{fmt('worktree.branch', { branch: agent.branch })}</span>}
      {agent.worktree_removed && <span class="sw-worktree-detail__removed">{t('worktree.removed')}</span>}
    </span>
  );
}
