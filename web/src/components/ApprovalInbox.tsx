import { useEffect, useRef, useState } from 'preact/hooks';
import { t, type MessageKey } from '../i18n';
import { postDecision, cutCodePoints, MAX_REASON, type DecisionResult } from '../state/approval';
import { useObservable, useStoreState } from '../state/hooks';
import { liveStore } from '../state/live';
import { replayActive } from '../state/replay';
import { get, type Store } from '../state/store';
import { useNow } from '../state/ticker';
import type { Request, State } from '../state/types';
import { EmptyState } from './EmptyState';
import { ChevronIcon, InboxIcon } from './icons';
import { Region } from './Region';
import { AgentText, atCap, Caution, escapeControls, hasHiddenControls, hasMasked } from './AgentText';
import { requestWord, RequestBadge, type RequestKind } from './StatusBadge';

/**
 * Approval inbox (FR-63, FR-64, FR-65, FR-66, FR-80).
 *
 * Pending permission requests are listed with tool, command, agent, change,
 * and a live age. Each card offers Approve and Deny (Deny takes an optional
 * reason). The inbox never decides by itself: a card leaves the pending list
 * when `approval.decision` reaches the store, not when the POST returns, so
 * live view, replay, and export show the same thing. The one exception is a
 * 409 or 404 answer, which moves the card to the decided list at once with a
 * notice, because that answer says the request is already settled elsewhere.
 *
 * Everything agent-originated (tool, command, summary, agent and change ids)
 * is rendered as text nodes only (SEC-09); bidirectional and format controls
 * are drawn as visible escapes, and text at the 2,000 code point cut carries a
 * notice, because Approve allows what the harness holds, not what is shown.
 * There is no bulk approve, by design.
 */

type DecideFn = (id: string, outcome: 'allow' | 'deny', message?: string) => Promise<DecisionResult>;

export interface ApprovalInboxProps {
  /** The store to read; default the dashboard's live store. */
  store?: Store;
  /** Posts one decision; default posts to the server with the in-memory token. */
  decide?: DecideFn;
  /** Freezes the clock used for ages (tests); default a shared one-second ticker that runs only while a card is pending. */
  now?: number;
}

type Closed = 'conflict' | 'gone';

/** How many decided requests the list draws (the store keeps up to 1,000). */
const DECIDED_SHOWN = 100;
/** A command longer than this, or with more lines, is clamped with a "Show all" toggle. */
const LONG_CHARS = 240;
const LONG_LINES = 4;
/**
 * A mouse or touch click this soon after a card moved is ignored: a card that leaves (it expires, or is decided
 * in another tab or the terminal) reflows the grid, and the click aimed at one card's Approve can land on the next.
 */
const SETTLE_MS = 500;

let nextDomId = 0;
const domId = (): string => `sw-approval-${++nextDomId}`;

// ------------------------------------------------------------------ helpers

const byRequestedAt = (a: Request, b: Request): number => {
  const x = a.requested_at ?? '';
  const y = b.requested_at ?? '';
  if (x !== y) return x < y ? -1 : 1;
  return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
};

/** Newest decision first; a request closed by a 409 (not yet resolved) sorts by when it was asked. */
const byDecidedAtDesc = (a: Request, b: Request): number => {
  const x = a.decided_at ?? a.requested_at ?? '';
  const y = b.decided_at ?? b.requested_at ?? '';
  if (x !== y) return x < y ? 1 : -1;
  return a.id < b.id ? 1 : a.id > b.id ? -1 : 0;
};

/** A duration as "12 s", "3 min 05 s", or "1 h 02 min". Negative (clock skew) reads as zero. */
export function formatDuration(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  const s = total % 60;
  const m = Math.floor(total / 60) % 60;
  const h = Math.floor(total / 3600);
  const pad = (n: number): string => String(n).padStart(2, '0');
  if (h > 0) return `${h} ${t('unit.h')} ${pad(m)} ${t('unit.min')}`;
  if (m > 0) return `${m} ${t('unit.min')} ${pad(s)} ${t('unit.s')}`;
  return `${s} ${t('unit.s')}`;
}

const parse = (time: string | null): number => (time === null ? NaN : Date.parse(time));

/** The age of a pending request at `now`, clamped to zero when the clock is behind. */
export function ageMs(r: Request, now: number): number {
  const at = parse(r.requested_at);
  return Number.isNaN(at) ? 0 : Math.max(0, now - at);
}

const BY_KEYS: Record<string, MessageKey> = {
  user: 'inbox.by.user',
  timeout: 'inbox.by.timeout',
  viewer_left: 'inbox.by.viewer_left',
  no_viewer: 'inbox.by.no_viewer',
  shutdown: 'inbox.by.shutdown',
};

/** The broker's reason words; anything else is shown as the text it is. */
const byLabel = (by: string): string => (Object.hasOwn(BY_KEYS, by) ? t(BY_KEYS[by]!) : by);

/** An outcome is matched exactly and never interpreted: "Allow please" is not "allow". */
function outcomeKind(outcome: string): RequestKind {
  switch (outcome) {
    case 'allow':
      return 'approved';
    case 'deny':
      return 'denied';
    case 'expired':
      return 'expired';
    case 'released':
      return 'released';
    default:
      return 'closed';
  }
}

function agentName(state: State, r: Request): string {
  const a = get(state.agents, r.agent_id);
  const id = r.agent_id === '' ? '-' : r.agent_id;
  return a !== undefined && a.type !== '' && a.type !== r.agent_id ? `${a.type} (${id})` : id;
}

/** The request's own change, else the requesting agent's change (the adapter does not stamp approval.request), else Unassigned. */
function changeName(state: State, r: Request): string {
  if (r.change_id !== '') return r.change_id;
  const fromAgent = get(state.agents, r.agent_id)?.change_id ?? '';
  return fromAgent === '' ? t('inbox.unassigned') : fromAgent;
}

const lineCount = (text: string): number => text.split('\n').length;
const charCount = (text: string): number => Array.from(text).length;
const isLong = (text: string): boolean => charCount(text) > LONG_CHARS || lineCount(text) > LONG_LINES;

/**
 * What the toggle opens: the total, not the part the clamp hides. The clamp cuts at four rendered lines, so on a
 * narrow card wrapped text hides more than a count of source lines or characters past 240 would say.
 */
function hiddenLabel(text: string): string {
  const lines = lineCount(text);
  if (lines > LONG_LINES) return `${t('inbox.show-all')}, ${lines} ${t('inbox.total.lines')}`;
  return `${t('inbox.show-all')}, ${charCount(text)} ${t('inbox.total.chars')}`;
}

/**
 * The text a person is asked to approve: the command, else the payload summary
 * when it says more than the tool name (a Write's path, a WebFetch's address;
 * with content capture off the summary is the tool name), else nothing.
 */
function detailOf(r: Request): { text: string; summary: boolean } {
  if (r.command !== '') return { text: r.command, summary: false };
  if (r.summary !== '' && r.summary !== r.tool) return { text: r.summary, summary: true };
  return { text: '', summary: false };
}

/**
 * The cautions a card or its announcement carries for what an agent wrote, each a way the card can read
 * differently from what Approve allows. `inbox.clamped` is listed while the text is long; the card drops it
 * once the user has opened the whole text.
 */
function cautionsOf(state: State, r: Request): MessageKey[] {
  const { text, summary } = detailOf(r);
  const out: MessageKey[] = [];
  // A summary is one line of one argument, cut at 200 characters; Approve still allows the whole call.
  // A command is shown whole, but the adapter logs every argument and Approve allows all of them.
  if (summary) out.push('inbox.partial');
  else if (text !== '') out.push('inbox.args');
  // The server masked a secret, and the masked span can hold code (SEC-06, SEC-07 spirit).
  if (hasMasked(r.command, r.summary, r.tool)) out.push('inbox.masked');
  if (atCap(text)) out.push('inbox.truncated');
  const type = get(state.agents, r.agent_id)?.type ?? '';
  if (hasHiddenControls(text) || hasHiddenControls(r.tool) || hasHiddenControls(type)) out.push('inbox.bidi');
  if (isLong(text)) out.push('inbox.clamped');
  return out;
}

/** The one-second ticker lives here, so only the age re-renders each second, and only while a card is pending. */
function Age({ r, fixed }: { r: Request; fixed: number | undefined }) {
  const now = useNow(fixed);
  return (
    <time dateTime={r.requested_at ?? undefined} data-testid="approval-age">
      {formatDuration(ageMs(r, now))}
    </time>
  );
}

// ----------------------------------------------------------------- the cards

interface CardProps {
  r: Request;
  agent: string;
  change: string;
  /** The cautions of this card (`cautionsOf`), computed with the agent's type. */
  base: MessageKey[];
  fixedNow: number | undefined;
  decide: DecideFn;
  onClosed: (id: string, why: Closed) => void;
  /** True while a card has just moved, so a click aimed before the move may have landed here. */
  settling: () => boolean;
}

function PendingCard({ r, agent, change, base, fixedNow, decide, onClosed, settling }: CardProps) {
  const [ids] = useState(domId);
  const [mode, setMode] = useState<'idle' | 'deny'>('idle');
  const [phase, setPhase] = useState<'idle' | 'sending' | 'sent'>('idle');
  const [error, setError] = useState<MessageKey | ''>('');
  const [reason, setReason] = useState('');
  const [expanded, setExpanded] = useState(false);
  const card = useRef<HTMLElement>(null);
  const reasonBox = useRef<HTMLTextAreaElement>(null);
  const denyButton = useRef<HTMLButtonElement>(null);
  const replay = useObservable(replayActive);
  const busy = phase !== 'idle';
  const detail = detailOf(r);
  const long = isLong(detail.text);
  const cautions = expanded ? base.filter((k) => k !== 'inbox.clamped') : base;
  const warnIds = cautions.map((k) => `${ids}-${k}`).join(' ');
  const left = MAX_REASON - Array.from(reason).length;

  useEffect(() => {
    if (mode === 'deny') reasonBox.current?.focus();
  }, [mode]);

  /** Ignores a pointer click right after the grid reflowed (keyboard activation has detail 0 and stays on its own card). */
  function stale(e: MouseEvent): boolean {
    if (e.detail === 0 || !settling()) return false;
    e.preventDefault();
    setError('inbox.moved');
    // The note is about one click: clear it, unless a later attempt replaced it.
    setTimeout(() => setError((k) => (k === 'inbox.moved' ? '' : k)), 4000);
    return true;
  }

  async function send(outcome: 'allow' | 'deny'): Promise<void> {
    setPhase('sending');
    setError('');
    // The buttons are about to be disabled; keep keyboard focus inside the card.
    card.current?.focus();
    const res = await decide(r.id, outcome, outcome === 'deny' ? reason : undefined);
    switch (res.kind) {
      case 'ok':
        // Stay put: the card moves when approval.decision arrives.
        setPhase('sent');
        return;
      case 'conflict':
        onClosed(r.id, 'conflict');
        return;
      case 'gone':
        onClosed(r.id, 'gone');
        return;
      case 'unauthorized':
        setError('inbox.error.unauthorized');
        break;
      default:
        setError('inbox.error.network');
    }
    setPhase('idle');
  }

  const status = phase === 'sending' ? t('inbox.sending') : phase === 'sent' ? t('inbox.sent') : error !== '' ? t(error) : '';
  const label = escapeControls(`${r.tool}, ${agent}`);
  return (
    <li class="sw-approval" data-testid="approval-card" data-request-id={r.id} data-status="pending">
      <article
        ref={card}
        tabIndex={-1}
        aria-labelledby={`${ids}-title`}
        aria-describedby={warnIds === '' ? undefined : warnIds}
        class="sw-approval__card"
      >
        <header class="sw-approval__head">
          <h4 id={`${ids}-title`} class="sw-approval__tool">
            {r.tool === '' ? '-' : <AgentText text={r.tool} />}
          </h4>
          <RequestBadge kind="pending" />
        </header>
        {detail.text === '' ? (
          <p class="sw-approval__nocmd">{t('inbox.nocommand')}</p>
        ) : (
          <>
            <span class="sw-approval__caption">{detail.summary ? t('inbox.summary') : t('inbox.command')}</span>
            <pre
              id={`${ids}-cmd`}
              class="sw-approval__command"
              data-clamped={long && !expanded ? 'true' : 'false'}
              data-source={detail.summary ? 'summary' : 'command'}
              data-testid="approval-command"
            >
              <AgentText text={detail.text} />
            </pre>
            {long && (
              <button
                type="button"
                class="sw-disclosure"
                aria-expanded={expanded ? 'true' : 'false'}
                aria-controls={`${ids}-cmd`}
                onClick={() => setExpanded((v) => !v)}
              >
                <span>{expanded ? t('inbox.show-less') : hiddenLabel(detail.text)}</span>
              </button>
            )}
          </>
        )}
        {cautions.map((k) => (
          <Caution key={k} id={`${ids}-${k}`}>
            {t(k)}
          </Caution>
        ))}
        <dl class="sw-approval__meta">
          <div>
            <dt>{t('inbox.field.agent')}</dt>
            <dd data-testid="approval-agent">
              <AgentText text={agent} />
            </dd>
          </div>
          <div>
            <dt>{t('inbox.field.change')}</dt>
            <dd data-testid="approval-change">{change}</dd>
          </div>
          <div>
            <dt>{t('inbox.field.age')}</dt>
            <dd>
              <Age r={r} fixed={fixedNow} />
            </dd>
          </div>
        </dl>
        {replay ? (
          // A replay decides nothing (FR-72, SEC-07): the card shows the request and offers no action; the server refuses one with 409 as well.
          <p class="sw-approval__hint" data-testid="approval-readonly">
            {t('replay.readonly')}
          </p>
        ) : mode === 'idle' ? (
          <div class="sw-approval__actions">
            <button
              type="button"
              class="sw-btn sw-btn--approve"
              disabled={busy}
              aria-label={`${t('inbox.approve')}: ${label}`}
              aria-describedby={warnIds === '' ? undefined : warnIds}
              onClick={(e) => {
                if (!stale(e)) void send('allow');
              }}
            >
              {t('inbox.approve')}
            </button>
            <button
              type="button"
              ref={denyButton}
              class="sw-btn sw-btn--deny"
              disabled={busy}
              aria-label={`${t('inbox.deny')}: ${label}`}
              onClick={(e) => {
                if (!stale(e)) setMode('deny');
              }}
            >
              {t('inbox.deny')}
            </button>
          </div>
        ) : (
          <form
            class="sw-approval__deny"
            onSubmit={(e) => {
              e.preventDefault();
              if (!busy) void send('deny');
            }}
            onKeyDown={(e) => {
              if (e.key === 'Escape' && !busy) {
                e.preventDefault();
                setMode('idle');
                queueMicrotask(() => denyButton.current?.focus());
              }
            }}
          >
            <label class="sw-approval__label" for={`${ids}-reason`}>
              {t('inbox.reason')}
            </label>
            <textarea
              id={`${ids}-reason`}
              ref={reasonBox}
              class="sw-approval__reason"
              rows={3}
              value={reason}
              disabled={busy}
              aria-describedby={`${ids}-reason-hint`}
              data-testid="approval-reason"
              onInput={(e) => {
                // At the limit the cut text equals the state, so Preact would skip the render and leave the
                // longer text in the field. Write the cut text back, then set the state.
                const box = e.currentTarget as HTMLTextAreaElement;
                const cut = cutCodePoints(box.value);
                if (cut !== box.value) box.value = cut;
                setReason(cut);
              }}
            />
            <p id={`${ids}-reason-hint`} class="sw-approval__hint">
              {t('inbox.reason.hint')} {left} {t('inbox.reason.left')}
            </p>
            <div class="sw-approval__actions">
              <button
                type="submit"
                class="sw-btn sw-btn--deny"
                disabled={busy}
                data-testid="approval-send-deny"
                onClick={(e) => void stale(e)}
              >
                {t('inbox.deny.send')}
              </button>
              <button
                type="button"
                class="sw-btn"
                disabled={busy}
                onClick={() => {
                  setMode('idle');
                  queueMicrotask(() => denyButton.current?.focus());
                }}
              >
                {t('inbox.deny.cancel')}
              </button>
            </div>
          </form>
        )}
        <p class="sw-approval__status" role="status" data-testid="approval-status">
          {status}
        </p>
      </article>
    </li>
  );
}

interface DecidedProps {
  r: Request;
  agent: string;
  closed: Closed | undefined;
}

function DecidedItem({ r, agent, closed }: DecidedProps) {
  const pending = r.status === 'pending';
  const kind: RequestKind = pending ? (closed === 'gone' ? 'gone' : 'resolved') : outcomeKind(r.outcome);
  const at = parse(r.decided_at);
  const from = parse(r.requested_at);
  const detail = detailOf(r).text;
  const took = !pending && !Number.isNaN(at) && !Number.isNaN(from) ? formatDuration(at - from) : '';
  return (
    <li class="sw-decided__item" data-testid="decided-item" data-request-id={r.id} data-status={kind}>
      <div class="sw-decided__row">
        <RequestBadge kind={kind} />
        <span class="sw-decided__tool">{r.tool === '' ? '-' : <AgentText text={r.tool} />}</span>
        <span class="sw-decided__agent">
          <AgentText text={agent} />
        </span>
        {!pending && r.by !== '' && (
          <span class="sw-decided__by">
            {t('inbox.by')} <AgentText text={byLabel(r.by)} />
          </span>
        )}
        {took !== '' && (
          <span class="sw-decided__took">
            {t('inbox.took')} {took}
          </span>
        )}
        {!pending && kind === 'closed' && r.outcome !== '' && <span class="sw-decided__outcome">
            <AgentText text={r.outcome} />
          </span>}
      </div>
      {detail !== '' && (
        <p class="sw-decided__command" data-source={r.command !== '' ? 'command' : 'summary'}>
          <AgentText text={detail} />
        </p>
      )}
      {pending && closed !== undefined && (
        <p class="sw-decided__note" role="status">
          {closed === 'gone' ? t('inbox.gone') : t('inbox.conflict')}
        </p>
      )}
    </li>
  );
}

// ---------------------------------------------------------------- the region

export function ApprovalInbox({ store = liveStore, decide = postDecision, now: fixedNow }: ApprovalInboxProps = {}) {
  const title = t('inbox.title');
  const state = useStoreState(store);
  const [closed, setClosed] = useState<ReadonlyMap<string, Closed>>(() => new Map());
  const [decidedOpen, setDecidedOpen] = useState(false);
  const [announcement, setAnnouncement] = useState({ n: 0, text: '' });
  const root = useRef<HTMLDivElement>(null);
  const seen = useRef<Set<string>>(new Set());
  const order = useRef<string[]>([]);
  const focused = useRef<string | null>(null);
  const movedAt = useRef(0);
  const settling = (): boolean => Date.now() - movedAt.current < SETTLE_MS;
  // Texts for the live region gathered by the effects of one render and spoken together,
  // so a later one never replaces an earlier one.
  const outbox = useRef<string[]>([]);

  const all = Object.values(state.requests);
  const pending = all.filter((r) => r.status === 'pending' && !closed.has(r.id)).sort(byRequestedAt);
  const settled = [
    ...all.filter((r) => r.status === 'resolved' || closed.has(r.id)),
  ].sort(byDecidedAtDesc);
  const shown = settled.slice(0, DECIDED_SHOWN);

  const onClosed = (id: string, why: Closed): void => {
    setClosed((m) => new Map(m).set(id, why));
    setDecidedOpen(true);
    setAnnouncement((a) => ({ n: a.n + 1, text: why === 'gone' ? t('inbox.gone') : t('inbox.conflict') }));
  };

  // A request closed by a 409 or 404 is forgotten once the real decision is in the
  // store (the item then shows the true outcome) or the request is gone from it.
  useEffect(() => {
    const stale = [...closed.keys()].filter((id) => get(state.requests, id)?.status !== 'pending');
    if (stale.length === 0) return;
    setClosed((m) => {
      const next = new Map(m);
      for (const id of stale) next.delete(id);
      return next;
    });
  }, [state, closed]);

  // Announce each new pending request through the live region (FR-84, NFR-09).
  useEffect(() => {
    const fresh = pending.filter((r) => !seen.current.has(r.id));
    seen.current = new Set(pending.map((r) => r.id));
    if (fresh.length > 0) {
      const text = fresh
        .map((r) =>
          [`${t('inbox.announce')}: ${escapeControls(`${r.tool}, ${agentName(state, r)}`)}`, ...cautionsOf(state, r).map((k) => t(k))].join('. '),
        )
        .join('. ');
      outbox.current.push(text);
    }
  });

  // Focus hand-off: when the card that had focus leaves the pending list, focus the next
  // pending card, else the inbox heading.
  useEffect(() => {
    const ids = pending.map((r) => r.id);
    const before = order.current;
    order.current = ids;
    // A card that was there moved when the one at its place changed (one left or came in ahead of it).
    if (ids.some((id, i) => i < before.length && before[i] !== id)) movedAt.current = Date.now();
    const lost = focused.current;
    if (lost === null || !before.includes(lost) || ids.includes(lost)) return;
    const active = document.activeElement;
    if (active !== null && active !== document.body && root.current?.contains(active) !== true) return; // focus is somewhere else
    focused.current = null;
    // The card the user was on is gone and any reason typed in it with it: say why, since focus moves.
    const gone = get(state.requests, lost);
    if (gone !== undefined && gone.status === 'resolved') {
      outbox.current.push(`${t('inbox.left')}: ${escapeControls(gone.tool)}, ${requestWord(outcomeKind(gone.outcome))}`);
    }
    const next = ids[Math.min(before.indexOf(lost), ids.length - 1)];
    const target =
      next === undefined
        ? document.getElementById('inbox-title')
        : [...(root.current?.querySelectorAll<HTMLElement>('[data-testid="approval-card"]') ?? [])]
            .find((li) => li.getAttribute('data-request-id') === next)
            ?.querySelector<HTMLElement>('article') ?? null;
    if (target === null) return;
    if (!target.hasAttribute('tabindex')) target.setAttribute('tabindex', '-1');
    target.focus();
  });

  // Declared after the effects that fill the outbox, so it runs after them in the same commit.
  useEffect(() => {
    if (outbox.current.length === 0) return;
    const text = outbox.current.join('. ');
    outbox.current = [];
    setAnnouncement((a) => ({ n: a.n + 1, text }));
  });

  const trackFocus = (e: FocusEvent): void => {
    const li = (e.target as Element | null)?.closest('[data-testid="approval-card"]');
    focused.current = li?.getAttribute('data-request-id') ?? null;
  };
  const dropFocus = (e: FocusEvent): void => {
    const to = e.relatedTarget as Node | null;
    if (to !== null && root.current?.contains(to) !== true) focused.current = null;
  };

  return (
    <Region id="inbox" index="01" title={title} className="sw-region--inbox">
      <div ref={root} class="sw-inbox" data-testid="approval-inbox" onFocusIn={trackFocus} onFocusOut={dropFocus}>
        <div class="sw-vh" role="status" aria-live="polite" aria-atomic="true" data-testid="approval-announcer">
          <span key={announcement.n}>{announcement.text}</span>
        </div>
        {pending.length === 0 ? (
          <EmptyState id="inbox" icon={<InboxIcon />} title={t('inbox.empty')} hint={t('inbox.hint')} region={title} variant="inline" />
        ) : (
          <section class="sw-inbox__pending" aria-labelledby="inbox-pending-title">
            <h3 id="inbox-pending-title" class="sw-inbox__subtitle" data-testid="approval-pending-title">
              {t('inbox.pending')} ({pending.length})
            </h3>
            <ul class="sw-approvals">
              {pending.map((r) => (
                <PendingCard
                  key={r.id}
                  r={r}
                  agent={agentName(state, r)}
                  change={changeName(state, r)}
                  base={cautionsOf(state, r)}
                  settling={settling}
                  fixedNow={fixedNow}
                  decide={decide}
                  onClosed={onClosed}
                />
              ))}
            </ul>
          </section>
        )}
        {settled.length > 0 && (
          <section class="sw-decided" aria-labelledby="inbox-decided-title">
            <h3 id="inbox-decided-title" class="sw-inbox__subtitle">
              <button
                type="button"
                class="sw-disclosure sw-decided__toggle"
                aria-expanded={decidedOpen ? 'true' : 'false'}
                aria-controls="inbox-decided-list"
                data-testid="decided-toggle"
                onClick={() => setDecidedOpen((v) => !v)}
              >
                <ChevronIcon />
                <span>
                  {t('inbox.decided')} ({settled.length})
                </span>
              </button>
            </h3>
            <div id="inbox-decided-list" hidden={!decidedOpen}>
              <ul class="sw-decided__list">
                {shown.map((r) => (
                  <DecidedItem key={r.id} r={r} agent={agentName(state, r)} closed={closed.get(r.id)} />
                ))}
              </ul>
              {settled.length > shown.length && <p class="sw-approval__hint">{t('inbox.decided.capped')}</p>}
            </div>
          </section>
        )}
      </div>
    </Region>
  );
}
