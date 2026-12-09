// The command panel's data (FR-45, design D7, D8; ARCHITECTURE §12). The latest user prompt is a notice read from
// `note` events as they pass, as the pause-lifted notice is (steer.ts): neither projector folds a note, so the
// projection, the event schema, the API, and the export are unchanged. It lives in browser memory only and is never
// written to storage, the URL, or a request (SEC-10). The text arrives already masked by internal/redact.
import { isHistory, type FreshOptions } from './fresh';
import { createObservable, type Observable } from './observable';
import { compareCodePoints, wellFormed } from './text';
import { MAIN_AGENT_ID, type Store } from './store';
import type { Agent, CrewEvent, State, WorkflowRun } from './types';

/** The prompt shown is cut to this many code points (design D8, accepted 2026-12-10). */
export const PROMPT_CODE_POINTS = 120;
/** The panel lists at most this many started agents and runs; the rest are counted. */
export const MAX_STARTED = 8;

/** The latest user prompt of a session, as the panel needs it. */
export interface PromptNotice {
  /** The session the prompt belongs to; the panel shows it only for the session on screen. */
  session: string;
  /** The event id. A new prompt has a new id. */
  id: string;
  /** The event time, as written, or null. */
  ts: string | null;
  /** The prompt text as stored and masked; "" when the event carries none (capture off, or a redacted export). */
  text: string;
  /** `prompt_len` (code points of the original), or null when the event has none. */
  len: number | null;
  /** True when the prompt arrived as news (animate once); false for history (final frame). */
  fresh: boolean;
}

/** The latest prompt seen by `trackPrompts`, or null. */
export const latestPrompt = createObservable<PromptNotice | null>(null);

/** Whether the export being shown was made with content (`ExportData.content`); null when the page is not an export. */
export const exportContent = createObservable<boolean | null>(null);

const payloadOf = (e: CrewEvent): Record<string, unknown> | null =>
  e.payload !== null && typeof e.payload === 'object' && !Array.isArray(e.payload) ? (e.payload as Record<string, unknown>) : null;

/** The notice for an event, or null when it is not a user prompt (a `task_notification`, a `skill`, a `turn_end`, anything else). */
export function noticeOf(e: CrewEvent, fresh: boolean): PromptNotice | null {
  if (e.kind !== 'note') return null;
  const p = payloadOf(e);
  if (p === null || p.type !== 'user_prompt') return null;
  const len = typeof p.prompt_len === 'number' && Number.isFinite(p.prompt_len) && p.prompt_len >= 0 ? p.prompt_len : null;
  return {
    session: typeof e.session_id === 'string' ? e.session_id : '',
    id: e.id,
    ts: typeof e.ts === 'string' ? e.ts : null,
    text: typeof p.prompt === 'string' ? p.prompt : '',
    len,
    fresh,
  };
}

/** Starts reading `user_prompt` notes from the store; returns the stop function. */
export function trackPrompts(store: Pick<Store, 'observe'>, into: Observable<PromptNotice | null> = latestPrompt, options: FreshOptions = {}): () => void {
  return store.observe((e) => {
    const history = isHistory(e, options);
    const n = e.kind === 'note' ? noticeOf(e, !history) : null;
    if (n !== null) {
      into.set(n);
      return;
    }
    // History after a fresh prompt (a forward scrub or seek, a catch-up) ends its illustration: the panel shows the
    // final frame and plays nothing for what it now lists (FR-72, FR-45).
    const shown = into.get();
    if (history && shown !== null && shown.fresh) into.set({ ...shown, fresh: false });
  });
}

/**
 * Sets the notice to the last prompt of `events` (a replay seek: the store was replaced, and observers do not see a
 * replace). History shows its final frame, so `fresh` is false. No prompt in them clears it.
 */
export function rebuildPrompt(events: readonly CrewEvent[], into: Observable<PromptNotice | null> = latestPrompt): void {
  for (let i = events.length - 1; i >= 0; i--) {
    const n = noticeOf(events[i]!, false);
    if (n !== null) {
      into.set(n);
      return;
    }
  }
  into.set(null);
}

// ------------------------------------------------------------------ what the pill shows

export interface PromptView {
  /** A leading slash command such as `/openspec-apply`, shown as its own token; "" when there is none. */
  command: string;
  /** The rest of the first 120 code points, whitespace collapsed, with `…` when the prompt was cut. */
  text: string;
}

/**
 * The first 120 code points of a prompt with every whitespace run collapsed to one space (design D8). A leading
 * slash command is split off as its own token. Counts code points with `Array.from`, so an emoji is one, and a lone
 * surrogate is made well formed first. Pure; both parts are rendered as text nodes (SEC-09).
 */
export function promptView(text: string): PromptView {
  const points = Array.from(wellFormed(text).replace(/\s+/g, ' ').trim());
  const cut = points.length > PROMPT_CODE_POINTS;
  const head = (cut ? points.slice(0, PROMPT_CODE_POINTS) : points).join('');
  const m = /^\/[A-Za-z0-9:_-]+(?=\s|$)/.exec(head);
  const command = m === null ? '' : m[0];
  return { command, text: head.slice(command.length).trimStart() + (cut ? '…' : '') };
}

/** What the pill says when it has no text to show (design D8). */
export type PromptNoticeKind = 'text' | 'notStored' | 'notInExport' | 'unavailable';

export function noticeKind(p: PromptNotice, content: boolean | null): PromptNoticeKind {
  if (p.text !== '') return 'text';
  if (p.len !== null) return 'notStored';
  return content === false ? 'notInExport' : 'unavailable';
}

// ------------------------------------------------------------------ the agents it started

export interface Started {
  /** The agent id, or the run id of a workflow run. */
  id: string;
  agent: Agent | null;
  run: WorkflowRun | null;
  /** When it started, ms. */
  at: number;
}

export interface StartedList {
  /** At most MAX_STARTED, in start order. */
  items: Started[];
  /** How many more there were. */
  more: number;
}

const ms = (t: string | null): number => (t === null ? Number.NaN : Date.parse(t));

/**
 * The sub-agents the orchestrator started, and the workflow runs it launched, at or after `since` (the prompt's
 * time), in start order and then by id, at most `MAX_STARTED` with the rest counted (FR-45). The list is
 * session-wide, not scoped to a change, because a prompt is. Pure.
 */
export function startedAfter(state: State, since: string | null): StartedList {
  const from = ms(since);
  if (!Number.isFinite(from)) return { items: [], more: 0 };
  const all: Started[] = [];
  for (const id of Object.keys(state.agents)) {
    const a = state.agents[id]!;
    const at = ms(a.started_at);
    if (a.id !== MAIN_AGENT_ID && a.parent_id === MAIN_AGENT_ID && at >= from) all.push({ id: a.id, agent: a, run: null, at });
  }
  for (const runId of Object.keys(state.workflows)) {
    const w = state.workflows[runId]!;
    const at = ms(w.started_at);
    if (w.agent_id === MAIN_AGENT_ID && at >= from) all.push({ id: w.run_id, agent: null, run: w, at });
  }
  all.sort((a, b) => a.at - b.at || compareCodePoints(a.id, b.id));
  return { items: all.slice(0, MAX_STARTED), more: Math.max(0, all.length - MAX_STARTED) };
}
