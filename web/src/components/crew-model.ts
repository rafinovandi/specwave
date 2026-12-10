// The crew tree as a pure function of the projection (FR-30 to FR-35). The
// canvas only draws what this returns, so layout rules are testable without a
// DOM. Nothing here writes state.
import { compareCodePoints } from '../state/text';
import { get, has, MAIN_AGENT_ID } from '../state/store';
import type { Agent, Group, State, WorkflowRun } from '../state/types';
import type { BadgeStatus } from './StatusBadge';

/** How a card is joined to its parent: solid wire for `explicit`, dashed for the others (FR-31). */
export type Link = 'explicit' | 'inferred' | 'unknown';

export interface Card {
  /** Card key: the run group's id, else the agent's id; `wf:<run id>` for a workflow run (FR-36). */
  key: string;
  /**
   * The agent the card shows: the group's latest member, or the agent itself.
   * For a workflow run card, a stand-in built from the run (id = key, no type).
   */
  agent: Agent;
  /** The workflow run a workflow run card shows, null for an agent card (FR-36). */
  workflow: WorkflowRun | null;
  /** Every member of the run group still in the projection, in order of joining (one agent when not grouped). */
  members: Agent[];
  /** Total runs (FR-32): the group's, else the agent's. */
  runs: number;
  /** Key of the parent card, or null for a root. */
  parent: string | null;
  link: Link;
  /** 0 for the orchestrator (and a parentless card when there is none), parent + 1 below. */
  depth: number;
  /** The change the card belongs to; "" is Unassigned (FR-33). The orchestrator has none. */
  change: string;
  /** Keys of the child cards, in reading order. */
  children: string[];
  /** 1-based position among cards with the same parent, and how many there are. */
  posinset: number;
  setsize: number;
  isRoot: boolean;
  /** Key of the head card a run sub-card hangs under; null for every other card (ADR-077). */
  runOf: string | null;
  /** The 1-based place of a run sub-card in its group, in order of joining; 0 for every other card. */
  runIndex: number;
  /** Keys of a head card's run sub-cards (the newest MAX_RUN_CARDS), in order; empty for a card with no runs. */
  runKeys: string[];
  /** How many of a head's runs are older than its sub-cards, drawn as one line; 0 when all are shown. */
  earlierRuns: number;
  /** For a head with runs, the place of the run its status and activity come from ("Run i of n"); else 0. */
  latestRun: number;
}

export interface Section {
  /** Change id, "" for Unassigned. */
  change: string;
  /** Shown name: the change's title, else its id; "" for Unassigned (the view names it). */
  name: string;
  /** Rows by depth, shallowest first; each row lists card keys in reading order. */
  rows: { depth: number; keys: string[] }[];
}

export interface Edge {
  from: string;
  to: string;
  link: Link;
}

export interface CrewModel {
  cards: Map<string, Card>;
  /** The orchestrator's card key, or null when the projection has no `main`. */
  root: string | null;
  /** Cards that are not the orchestrator, grouped by change. */
  sections: Section[];
  edges: Edge[];
  /** Every card key in reading order: orchestrator, then each section by depth. Keyboard order. */
  order: string[];
  /** Layout signature: changes when a card, a parent link, or a section changes, not when text does. */
  signature: string;
}

/** The key prefix of a run sub-card. Agent ids never hold a colon (event.ValidIdent). */
export const RUN_KEY_PREFIX = 'run:';

/** The card key of an agent's run sub-card. */
export function runKey(agentId: string): string {
  return RUN_KEY_PREFIX + agentId;
}

/** A head card shows at most this many run sub-cards, the newest; older runs are one line (ADR-077). */
export const MAX_RUN_CARDS = 6;

function startedKey(a: Agent): number {
  return a.started_at === null ? Number.NEGATIVE_INFINITY : Date.parse(a.started_at);
}

/** The key prefix of a workflow run card. Agent ids never hold a colon (event.ValidIdent). */
export const WORKFLOW_KEY_PREFIX = 'wf:';

/** The card key of a workflow run. */
export function workflowKey(runId: string): string {
  return WORKFLOW_KEY_PREFIX + runId;
}

/** The workflow run an agent is a member of, when the run is in the projection (FR-37). */
function runOf(state: State, agent: Agent): WorkflowRun | undefined {
  return agent.workflow_run === '' ? undefined : get(state.workflows, agent.workflow_run);
}

/**
 * The run group an agent belongs to, when the group lists it (FR-32). A
 * workflow run member is drawn under its run instead, never in a run group.
 */
function groupOf(state: State, agent: Agent): Group | undefined {
  if (runOf(state, agent) !== undefined) return undefined;
  const g = agent.group === '' ? undefined : get(state.groups, agent.group);
  return g !== undefined && g.agents.includes(agent.id) ? g : undefined;
}

/** A group's card key: its id, or its first member outside a workflow run when that id is a run member's. */
function groupKeyOf(state: State, g: Group): string {
  const first = get(state.agents, g.id);
  if (first === undefined || runOf(state, first) === undefined) return g.id;
  for (const m of g.agents) {
    const a = get(state.agents, m);
    if (a !== undefined && runOf(state, a) === undefined) return m;
  }
  return g.id;
}

function cardKeyOf(state: State, agent: Agent): string {
  const g = groupOf(state, agent);
  return g === undefined ? agent.id : groupKeyOf(state, g);
}

/** The badge a workflow run status shows (FR-36). */
export function workflowStatus(w: WorkflowRun): BadgeStatus {
  return w.status;
}

/** The status a card's badge shows: the run's for a workflow run card, else the agent's. */
export function cardStatus(card: Card): BadgeStatus {
  return card.workflow !== null ? workflowStatus(card.workflow) : displayStatus(card.agent);
}

/** The stand-in agent of a workflow run card: only id, status and started_at are read. */
function runAgent(key: string, w: WorkflowRun): Agent {
  return {
    id: key, type: '', model: '', parent_id: '', parent_source: '', change_id: '',
    status: w.status === 'unknown' ? 'queued' : w.status, activity: '', activity_call_id: '',
    peak_context: 0, context_window: 0, worktree: '', branch: '', worktree_source: '', worktree_removed: false,
    paused: false, notes: [], files: [], runs: 0, group: '',
    workflow_run: '', workflow_link: '', started_at: w.started_at, ended_at: w.ended_at,
  };
}

/** The status a badge shows: a paused agent that would read queued or running reads paused. */
export function displayStatus(a: Agent): BadgeStatus {
  return a.paused && (a.status === 'queued' || a.status === 'running') ? 'paused' : a.status;
}

/** The link kind for an agent's parent_source; anything but explicit or inferred is unknown. */
export function linkOf(source: string): Link {
  return source === 'explicit' ? 'explicit' : source === 'inferred' ? 'inferred' : 'unknown';
}

/**
 * The crew tree. `collapsed` holds the keys of workflow run cards whose
 * members (and their sub-trees) are hidden (FR-36: Enter toggles them).
 */
export function buildCrew(state: State, collapsed: ReadonlySet<string> = new Set()): CrewModel {
  const cards = new Map<string, Card>();

  // One card per run group, one per agent that is in none.
  for (const id of Object.keys(state.agents)) {
    const agent = state.agents[id]!;
    const key = cardKeyOf(state, agent);
    if (cards.has(key)) continue;
    const g = groupOf(state, agent);
    const all = g === undefined ? [agent] : g.agents.map((m) => get(state.agents, m)).filter((m): m is Agent => m !== undefined);
    // A group's workflow run members are drawn under their run (FR-37).
    const members = all.filter((m) => m === agent || runOf(state, m) === undefined);
    const latest = g === undefined ? undefined : get(state.agents, g.latest);
    // When the group's latest run belongs to a workflow run, the head shows the latest of its own runs:
    // the latest start, a tie going to the later member, as the projector picks the group's latest.
    let rep = latest !== undefined && members.includes(latest) ? latest : undefined;
    if (rep === undefined) {
      for (const m of members) if (rep === undefined || startedKey(m) >= startedKey(rep)) rep = m;
      rep ??= agent;
    }
    cards.set(key, {
      key,
      agent: rep,
      workflow: null,
      members,
      runs: g === undefined ? rep.runs : members.length === all.length ? g.runs : members.reduce((n, m) => n + m.runs, 0),
      parent: null,
      link: 'unknown',
      depth: 0,
      change: rep.id === MAIN_AGENT_ID ? '' : rep.change_id,
      children: [],
      posinset: 1,
      setsize: 1,
      isRoot: rep.id === MAIN_AGENT_ID,
      runOf: null,
      runIndex: 0,
      runKeys: [],
      earlierRuns: 0,
      latestRun: 0,
    });
  }

  // One card per workflow run (FR-36), its members beneath it.
  for (const runId of Object.keys(state.workflows)) {
    const w = state.workflows[runId]!;
    const key = workflowKey(runId);
    const members = w.members
      .map((m) => get(state.agents, m))
      .filter((m): m is Agent => m !== undefined && m.workflow_run === runId);
    const launcher = get(state.agents, w.agent_id);
    const change =
      launcher !== undefined && launcher.id !== MAIN_AGENT_ID ? launcher.change_id : (members[0]?.change_id ?? '');
    cards.set(key, {
      key, agent: runAgent(key, w), workflow: w, members, runs: 0, parent: null, link: 'unknown', depth: 0,
      change, children: [], posinset: 1, setsize: 1, isRoot: false,
      runOf: null, runIndex: 0, runKeys: [], earlierRuns: 0, latestRun: 0,
    });
  }

  const root = cards.has(MAIN_AGENT_ID) ? MAIN_AGENT_ID : null;

  // Parents. A missing, unknown, or self parent hangs the card under the orchestrator with a dashed wire.
  // A workflow run hangs under the agent that launched it (the harness reported the launch from it), and
  // a run member under its run, solid when the harness named the run, dashed when inferred (FR-37).
  for (const c of cards.values()) {
    if (c.isRoot) continue;
    if (c.workflow !== null) {
      const launcher = get(state.agents, c.workflow.agent_id);
      const pkey = launcher === undefined ? null : cardKeyOf(state, launcher);
      if (pkey !== null && cards.has(pkey)) {
        c.parent = pkey;
        c.link = 'explicit';
      } else if (root !== null) {
        c.parent = root;
        c.link = 'unknown';
      }
      continue;
    }
    const run = runOf(state, c.agent);
    if (run !== undefined && cards.has(workflowKey(run.run_id))) {
      c.parent = workflowKey(run.run_id);
      c.link = linkOf(c.agent.workflow_link);
      continue;
    }
    const pid = c.agent.parent_id;
    const parentAgent = pid === '' ? undefined : get(state.agents, pid);
    const pkey = parentAgent === undefined ? null : cardKeyOf(state, parentAgent);
    if (pkey !== null && pkey !== c.key && cards.has(pkey)) {
      c.parent = pkey;
      c.link = linkOf(c.agent.parent_source);
    } else if (root !== null) {
      c.parent = root;
      c.link = 'unknown';
    }
  }

  // A cycle in the links (hand-built state) is cut by hanging its members under the orchestrator.
  for (const c of cards.values()) {
    const seen = new Set<string>([c.key]);
    for (let p = c.parent; p !== null; p = cards.get(p)?.parent ?? null) {
      if (seen.has(p)) {
        c.parent = root !== null && root !== c.key ? root : null;
        c.link = 'unknown';
        break;
      }
      seen.add(p);
    }
  }

  // A collapsed workflow run hides its members and everything below them.
  if (collapsed.size > 0) {
    const hidden: string[] = [];
    for (const c of cards.values()) {
      for (let p = c.parent; p !== null; p = cards.get(p)?.parent ?? null) {
        if (collapsed.has(p) && cards.get(p)?.workflow !== null) {
          hidden.push(c.key);
          break;
        }
      }
    }
    for (const k of hidden) cards.delete(k);
  }

  // Depth: 0 for a card with no parent, parent + 1 below it. Links are acyclic here.
  const memo = new Map<string, number>();
  for (const c of cards.values()) {
    const chain: Card[] = [];
    let base = -1;
    for (let cur: Card | undefined = c; cur !== undefined; cur = cur.parent === null ? undefined : cards.get(cur.parent)) {
      const known = memo.get(cur.key);
      if (known !== undefined) {
        base = known;
        break;
      }
      chain.push(cur);
    }
    for (let i = chain.length - 1; i >= 0; i--) {
      base += 1;
      memo.set(chain[i]!.key, base);
      chain[i]!.depth = base;
    }
  }

  // Reading order: by depth, then by the parent's place in the row above, then start time, then id.
  const byDepth = new Map<number, Card[]>();
  for (const c of cards.values()) {
    const row = byDepth.get(c.depth);
    if (row === undefined) byDepth.set(c.depth, [c]);
    else row.push(c);
  }
  const rank = new Map<string, number>();
  let next = 0;
  for (const d of [...byDepth.keys()].sort((a, b) => a - b)) {
    const row = byDepth.get(d)!;
    row.sort((a, b) => {
      const pa = a.parent === null ? -1 : (rank.get(a.parent) ?? -1);
      const pb = b.parent === null ? -1 : (rank.get(b.parent) ?? -1);
      if (pa !== pb) return pa - pb;
      const sa = startedKey(a.agent);
      const sb = startedKey(b.agent);
      if (sa !== sb) return sa < sb ? -1 : 1;
      return compareCodePoints(a.key, b.key);
    });
    for (const c of row) rank.set(c.key, next++);
  }
  const ranked = [...cards.values()].sort((a, b) => rank.get(a.key)! - rank.get(b.key)!);

  // Run sub-cards (ADR-077): a head with two or more members outside workflow runs, built after the
  // collapse step so a hidden head has none. They sit one level below the head, ahead of the cards it
  // spawned, and take no part in rows or wires: the canvas draws them in the head's stack.
  const heads: Card[] = [];
  for (const head of ranked) {
    if (head.isRoot || head.workflow !== null || head.members.length < 2) continue;
    const first = head.members.length - Math.min(head.members.length, MAX_RUN_CARDS);
    head.earlierRuns = first;
    head.latestRun = head.members.indexOf(head.agent) + 1;
    head.members.slice(first).forEach((m, i) => {
      const key = runKey(m.id);
      head.runKeys.push(key);
      cards.set(key, {
        key, agent: m, workflow: null, members: [m], runs: m.runs, parent: head.key, link: head.link,
        depth: head.depth + 1, change: head.change, children: [], posinset: i + 1, setsize: 0, isRoot: false,
        runOf: head.key, runIndex: first + i + 1, runKeys: [], earlierRuns: 0, latestRun: 0,
      });
    });
    heads.push(head);
  }

  // Children and positions among siblings.
  const siblings = new Map<string | null, Card[]>();
  for (const c of ranked) {
    const list = siblings.get(c.parent);
    if (list === undefined) siblings.set(c.parent, [c]);
    else list.push(c);
  }
  for (const [parent, list] of siblings) {
    const lead = parent === null ? 0 : cards.get(parent)!.runKeys.length;
    list.forEach((c, i) => {
      c.posinset = lead + i + 1;
      c.setsize = lead + list.length;
    });
    if (parent !== null) cards.get(parent)!.children = list.map((c) => c.key);
  }
  for (const head of heads) {
    head.children = [...head.runKeys, ...head.children];
    for (const k of head.runKeys) cards.get(k)!.setsize = head.children.length;
  }

  // Sections: changes in board order, then ids the projection does not list, then Unassigned.
  const present = new Set<string>();
  for (const c of ranked) if (!c.isRoot) present.add(c.change);
  const known = Object.keys(state.changes)
    .filter((id) => present.has(id))
    .sort((a, b) => state.changes[a]!.order - state.changes[b]!.order || compareCodePoints(a, b));
  const unlisted = [...present].filter((id) => id !== '' && !has(state.changes, id)).sort(compareCodePoints);
  const changes = [...known, ...unlisted, ...(present.has('') ? [''] : [])];
  const sections: Section[] = changes.map((change) => {
    const rows = new Map<number, string[]>();
    for (const c of ranked) {
      if (c.isRoot || c.change !== change) continue;
      const row = rows.get(c.depth);
      if (row === undefined) rows.set(c.depth, [c.key]);
      else row.push(c.key);
    }
    const ch = get(state.changes, change);
    return {
      change,
      name: change === '' ? '' : ch !== undefined && ch.title !== '' ? ch.title : change,
      rows: [...rows.keys()].sort((a, b) => a - b).map((depth) => ({ depth, keys: rows.get(depth)! })),
    };
  });

  const order: string[] = [];
  const rootCards = ranked.filter((c) => c.isRoot).map((c) => c.key);
  order.push(...rootCards);
  for (const s of sections) for (const r of s.rows) order.push(...r.keys);
  // A head's run sub-cards follow it in reading order (ArrowDown goes head, Run 1, Run 2, then the next card).
  if (heads.length > 0) {
    const withRuns = order.flatMap((k) => [k, ...cards.get(k)!.runKeys]);
    order.length = 0;
    order.push(...withRuns);
  }

  const edges: Edge[] = [];
  for (const k of order) {
    const c = cards.get(k)!;
    if (c.runOf === null && c.parent !== null) edges.push({ from: c.parent, to: c.key, link: c.link });
  }

  const signature = order
    .map((k) => {
      const c = cards.get(k)!;
      return `${k}>${c.parent ?? ''}:${c.link}:${c.change}${c.workflow !== null ? `:${c.members.length}` : ''}${c.runKeys.length > 0 ? `#${c.runKeys.length}+${c.earlierRuns}` : ''}`;
    })
    .join('|');

  return { cards, root, sections, edges, order, signature };
}

/** The accent family for an agent type: a stable hash into the eight `--agent-*` tokens, slate for the orchestrator (decorative; the type is always written). */
const ACCENTS = ['blue', 'sky', 'teal', 'green', 'amber', 'pink', 'violet'] as const;
export function accentOf(type: string, isRoot: boolean): string {
  if (isRoot || type === '') return 'slate';
  let h = 0x811c9dc5;
  for (let i = 0; i < type.length; i++) {
    h ^= type.charCodeAt(i);
    h = Math.imul(h, 0x01000193) >>> 0;
  }
  return ACCENTS[h % ACCENTS.length]!;
}
