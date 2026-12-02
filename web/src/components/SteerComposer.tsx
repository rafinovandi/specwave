import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks';
import { t, type MessageKey } from '../i18n';
import { useObservable } from '../state/hooks';
import { connection } from '../state/live';
import type { Observable } from '../state/observable';
import { replayActive } from '../state/replay';
import { get, MAIN_AGENT_ID } from '../state/store';
import {
  dismissPauseNotice,
  liveSteerApi,
  MAX_NOTE,
  noteLength,
  pauseKey,
  pauseLifted,
  steerEnabled,
  type SteerApi,
  type SteerResult,
} from '../state/steer';
import type { Agent, Connection, Note, State } from '../state/types';
import { AgentText } from './AgentText';
import { cardName } from './AgentCard';
import type { Card } from './crew-model';
import { fmt, formatClock, formatCount } from './format';
import { Icon } from './icons';
import { StatusBadge } from './StatusBadge';

/** Why the composer and the pause toggle are off, or null when they are on (TRD §5.8; ARCHITECTURE §7.5). */
export function blockedReason(o: { replay: boolean; steer: boolean | null; conn: Connection; ended: boolean }): MessageKey | null {
  if (o.replay) return 'steer.replay';
  if (o.steer === false) return 'steer.off';
  if (o.conn.state !== 'connected') return 'steer.offline';
  if (o.ended) return 'steer.ended';
  return null;
}

/** Whether an agent can no longer take a note or a pause: it ended, or its session did. */
export const agentEnded = (a: Agent, state: State): boolean => a.status === 'done' || a.status === 'failed' || state.session.ended_at !== null;

const VIA_KEYS: Record<string, MessageKey> = {
  'tool.pre': 'steer.via.tool.pre',
  'tool.post': 'steer.via.tool.post',
  'agent.stop': 'steer.via.agent.stop',
  'session.end': 'steer.via.session.end',
};

/** The error line for a refused or failed call, or '' when the call went through or steering turned out to be off. */
export function errorKey(r: SteerResult, pause = false): MessageKey | null {
  switch (r.kind) {
    case 'ok':
    case 'disabled':
      return null;
    case 'unauthorized':
      return 'steer.err.unauthorized';
    case 'error':
      return 'steer.err.failed';
    case 'refused':
      switch (r.code) {
        case 'agent_not_running':
          return 'steer.err.notRunning';
        case 'agent_ambiguous':
          return 'steer.err.ambiguous';
        case 'queue_full':
          return 'steer.err.queueFull';
        case 'pause_full':
          return 'steer.err.pauseFull';
        case 'busy':
          return 'steer.err.busy';
        case 'invalid_note':
        case 'invalid_pause':
          return pause ? 'steer.err.failed' : 'steer.err.invalid';
        default:
          return 'steer.err.failed';
      }
  }
}

type Seams = {
  api: SteerApi;
  steer: Observable<boolean | null>;
  session: string;
};

type BoxProps = Seams & {
  /** The agent the note is for. */
  targetId: string;
  label: string;
  hint: string;
  blocked: MessageKey | null;
  idBase: string;
  /** Text to start with: the user's own expired note on resend, else empty. */
  initial?: string;
  /** Focus the note box when it appears (resend). */
  focusOnMount?: boolean;
  /** Called after the server accepted the note. */
  onSent?: () => void;
  onCancel?: () => void;
  onError: (key: MessageKey | null) => void;
  testid: string;
};

/**
 * One note box (FR-67): at most 2,000 characters, the text posted exactly as
 * typed. Over the limit the box keeps the text and submit is off, with the
 * count saying why. The box never fills itself: `initial` is only ever the
 * person's own expired note, passed in after they chose to resend it (SEC-11).
 */
function NoteBox(p: BoxProps) {
  const [text, setText] = useState(p.initial ?? '');
  const [busy, setBusy] = useState(false);
  const box = useRef<HTMLTextAreaElement>(null);
  const inFlight = useRef(false);
  useEffect(() => {
    if (p.focusOnMount === true) box.current?.focus();
  }, []);
  const n = noteLength(text);
  const over = n > MAX_NOTE;
  const disabled = p.blocked !== null;
  // Send stays enabled (aria-disabled) while its call runs, so a focused button never turns disabled and drops focus (FR-84); a press then is ignored.
  const valid = !disabled && !over && text.trim() !== '';
  const countId = `${p.idBase}-count`;
  const hintId = `${p.idBase}-hint`;
  const whyId = `${p.idBase}-why`;

  const submit = async (): Promise<void> => {
    if (!valid || inFlight.current) return;
    inFlight.current = true;
    setBusy(true);
    p.onError(null);
    const r = await p.api.post(p.targetId, text, p.session === '' ? {} : { session: p.session });
    inFlight.current = false;
    setBusy(false);
    if (r.kind === 'disabled') p.steer.set(false);
    p.onError(errorKey(r));
    if (r.kind === 'ok') {
      setText('');
      p.onSent?.();
    }
    // Keep keyboard focus in the box after every result; a box that closes (resend) hands focus on in its parent.
    box.current?.focus();
  };

  return (
    <form
      class="sw-steer__form"
      data-testid={p.testid}
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <label class="sw-steer__label" for={`${p.idBase}-text`}>
        {p.label}
      </label>
      <textarea
        id={`${p.idBase}-text`}
        ref={box}
        class="sw-steer__text"
        rows={3}
        value={text}
        disabled={disabled}
        aria-invalid={over ? 'true' : undefined}
        aria-describedby={disabled ? `${countId} ${whyId}` : `${countId} ${hintId}`}
        data-testid="steer-text"
        onInput={(e) => setText((e.currentTarget as HTMLTextAreaElement).value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
            e.preventDefault();
            void submit();
          } else if (e.key === 'Escape' && text !== '') {
            // Escape closes the panel, which would drop a draft; with one, it only leaves the box.
            e.stopPropagation();
            (e.currentTarget as HTMLTextAreaElement).blur();
          }
        }}
      />
      <p id={countId} class={over ? 'sw-steer__count sw-steer__count--over' : 'sw-steer__count'} data-testid="steer-count">
        {over
          ? fmt('steer.over', { n: formatCount(n), max: formatCount(MAX_NOTE), over: formatCount(n - MAX_NOTE) })
          : fmt('steer.count', { n: formatCount(n), max: formatCount(MAX_NOTE) })}
      </p>
      {disabled ? (
        <p id={whyId} class="sw-steer__why" data-testid="steer-disabled">
          <Icon>
            <circle cx="12" cy="12" r="8.5" />
            <path d="M12 11v5M12 8v.1" />
          </Icon>
          <span>{t(p.blocked as MessageKey)}</span>
        </p>
      ) : (
        <p id={hintId} class="sw-steer__hint">
          {p.hint}
        </p>
      )}
      <div class="sw-steer__actions">
        <button type="submit" class="sw-btn sw-btn--send" disabled={!valid} aria-disabled={busy ? 'true' : undefined} data-testid="steer-send">
          {busy ? t('steer.sending') : t('steer.send')}
        </button>
        {p.onCancel !== undefined && (
          <button type="button" class="sw-btn" onClick={p.onCancel} data-testid="steer-cancel">
            {t('steer.cancel')}
          </button>
        )}
      </div>
    </form>
  );
}

/** "via" as words: a known hook as a phrase, anything else as the server sent it (a text node). */
function viaWords(via: string): string {
  const k = VIA_KEYS[via];
  return k !== undefined ? t(k) : via;
}

type NoteRowProps = {
  note: Note;
  settled: boolean;
  busy: boolean;
  blocked: boolean;
  onWithdraw: (n: Note) => void;
  onResend: (n: Note) => void;
  /** Registers the row's element, so focus can move to it when its Withdraw button goes away. */
  setEl: (id: string, el: HTMLElement | null) => void;
};

function NoteRow({ note, settled, busy, blocked, onWithdraw, onResend, setEl }: NoteRowProps) {
  const queuedAt = formatClock(note.queued_at);
  const when = formatClock(note.delivered_at);
  const detail =
    note.status === 'queued'
      ? fmt('steer.noteQueued', { time: queuedAt })
      : note.status === 'delivered'
        ? fmt('steer.noteDelivered', { time: when, via: viaWords(note.via) })
        : note.status === 'expired'
          ? t('steer.noteExpired')
          : t('steer.noteWithdrawn');
  return (
    <li
      class="sw-steer__note"
      tabIndex={-1}
      ref={(el) => setEl(note.id, el)}
      data-testid="steer-note" data-note-id={note.id} data-status={note.status}>
      <div class="sw-steer__nhead">
        <StatusBadge status={note.status} />
        <span class="sw-steer__ndetail">{detail}</span>
      </div>
      {note.text === '' ? (
        <p class="sw-steer__ntext sw-steer__ntext--none" data-testid="steer-note-unrecorded">
          {t('steer.noteUnrecorded')}
        </p>
      ) : (
        <p class="sw-steer__ntext">
          <AgentText text={note.text} />
        </p>
      )}
      <div class="sw-steer__nactions">
        {note.status === 'queued' && !settled && (
          <button
            type="button"
            class="sw-btn"
            disabled={blocked}
            aria-disabled={busy ? 'true' : undefined}
            aria-label={fmt('steer.withdrawNote', { time: queuedAt })}
            onClick={() => onWithdraw(note)}
            data-testid="steer-withdraw"
          >
            {t('steer.withdraw')}
          </button>
        )}
        {note.status === 'expired' && note.text !== '' && (
          <button
            type="button"
            class="sw-btn"
            aria-label={fmt('steer.resendNote', { time: queuedAt })}
            onClick={() => onResend(note)}
            data-testid="steer-resend"
          >
            {t('steer.resend')}
          </button>
        )}
      </div>
    </li>
  );
}

type Props = {
  card: Card;
  state: State;
  api?: SteerApi;
  /** The server's `interaction.steer` (null: not known yet). */
  steer?: Observable<boolean | null>;
  conn?: Observable<Connection>;
  replay?: Observable<boolean>;
  lifted?: typeof pauseLifted;
};

/**
 * The steering surface of the detail panel (FR-67, FR-6A, FR-6C, FR-80): a
 * note box, the agent's notes with their states, and the pause toggle. State
 * shows only what events reported (no optimistic rows), so a replay and an
 * export read the same. Nothing is composed or sent by itself: the box holds
 * what the person typed, and the only pre-fill is their own expired note after
 * they choose Resend to orchestrator (SEC-11). All note and agent text is a
 * text node (SEC-09). Key the component by the session and the agent (the
 * caller does): a draft or an open Resend box never moves to another agent, and
 * never to another session, where `main` is also the orchestrator and a note
 * would go to a session the person did not choose.
 */
export function SteerComposer({
  card,
  state,
  api = liveSteerApi,
  steer = steerEnabled,
  conn = connection,
  replay = replayActive,
  lifted = pauseLifted,
}: Props) {
  const a = card.agent;
  const name = cardName(card);
  const steerOn = useObservable(steer);
  const link = useObservable(conn);
  const inReplay = useObservable(replay);
  const liftedIds = useObservable(lifted);
  const [announce, setAnnounce] = useState('');
  const [error, setError] = useState<MessageKey | null>(null);
  const [pauseBusy, setPauseBusy] = useState(false);
  const [withdrawing, setWithdrawing] = useState('');
  const [late, setLate] = useState<ReadonlySet<string>>(new Set());
  const [resend, setResend] = useState<{ text: string; n: number; from: string } | null>(null);
  const resendCount = useRef(0);
  const rows = useRef(new Map<string, HTMLElement>());
  const setRowEl = (id: string, el: HTMLElement | null): void => {
    if (el === null) rows.current.delete(id);
    else rows.current.set(id, el);
  };
  const pauseBtn = useRef<HTMLButtonElement>(null);
  const section = useRef<HTMLElement>(null);
  // Where focus goes when the control it is on goes away (the Resend box closing, Dismiss): set at the press, applied once the DOM has changed.
  const refocus = useRef<'resend' | 'pause' | null>(null);
  const resendFrom = useRef('');
  useLayoutEffect(() => {
    const want = refocus.current;
    if (want === null) return;
    refocus.current = null;
    const row = rows.current.get(resendFrom.current);
    const target =
      want === 'resend'
        ? (row?.querySelector<HTMLElement>('[data-testid="steer-resend"]') ?? row)
        : pauseBtn.current !== null && !pauseBtn.current.disabled
          ? pauseBtn.current
          : section.current;
    target?.focus();
  });
  const closeResend = (): void => {
    resendFrom.current = resend?.from ?? '';
    refocus.current = 'resend';
    setResend(null);
  };
  const seams: Seams = { api, steer, session: state.session.id };

  const blocked = blockedReason({ replay: inReplay, steer: steerOn, conn: link, ended: agentEnded(a, state) });
  const orchestrator = get(state.agents, MAIN_AGENT_ID);
  const orchBlocked: MessageKey | null =
    blockedReason({ replay: inReplay, steer: steerOn, conn: link, ended: false }) ??
    (orchestrator === undefined || agentEnded(orchestrator, state) ? 'steer.noOrchestrator' : null);
  const lifts = !a.paused && liftedIds.has(pauseKey(state.session.id, a.id));

  // Announce each change the events report (never an optimistic one): a note that arrived or changed state, a pause, a lifted pause.
  const seen = useRef<{ notes: Map<string, string>; paused: boolean; lifted: boolean } | null>(null);
  useEffect(() => {
    const before = seen.current;
    seen.current = { notes: new Map(a.notes.map((n) => [n.id, n.status])), paused: a.paused, lifted: lifts };
    if (before === null) return;
    const parts: string[] = [];
    for (const n of a.notes) {
      const was = before.notes.get(n.id);
      if (was === n.status) continue;
      if (n.status === 'queued') parts.push(fmt('steer.announce.queued', { agent: name }));
      else if (n.status === 'delivered') parts.push(fmt('steer.announce.delivered', { agent: name, time: formatClock(n.delivered_at) }));
      else if (n.status === 'expired') parts.push(fmt('steer.announce.expired', { agent: name }));
      else parts.push(fmt('steer.announce.withdrawn', { agent: name }));
    }
    // A paused agent that ends is cleared by agent.stop, not resumed: say nothing then (its status change is announced elsewhere).
    if (a.paused !== before.paused && (a.paused || !agentEnded(a, state))) parts.push(fmt(a.paused ? 'steer.announce.paused' : 'steer.announce.resumed', { agent: name }));
    if (lifts && !before.lifted) parts.push(fmt('steer.pauseLiftedLong', { agent: name }));
    if (parts.length > 0) setAnnounce(parts.join(' '));
  }, [a.notes, a.paused, lifts]);

  const onResult = (r: SteerResult, pause = false): void => {
    if (r.kind === 'disabled') steer.set(false);
    setError(errorKey(r, pause));
  };

  const withdraw = async (n: Note): Promise<void> => {
    // The button stays enabled (aria-disabled) while its call runs so focus is not lost; a press then is ignored.
    if (withdrawing !== '') return;
    setWithdrawing(n.id);
    setError(null);
    const r = await api.withdraw(a.id, n.id, seams.session === '' ? {} : { session: seams.session });
    setWithdrawing('');
    if (r.kind === 'refused' && r.status === 409) {
      // Delivered, expired, or withdrawn a moment ago: the event shows which; the action is gone either way.
      setLate((cur) => new Set(cur).add(n.id));
      setError('steer.err.late');
      rows.current.get(n.id)?.focus();
      return;
    }
    onResult(r);
    // The Withdraw button goes away once the event arrives; keyboard focus moves to the note's row, not to the page.
    if (r.kind === 'ok') rows.current.get(n.id)?.focus();
  };

  const togglePause = async (): Promise<void> => {
    // The toggle stays enabled (aria-disabled) while its call runs so focus is not lost; a press then is ignored.
    if (pauseBusy) return;
    setPauseBusy(true);
    setError(null);
    const opts = seams.session === '' ? {} : { session: seams.session };
    const r = a.paused ? await api.resume(a.id, opts) : await api.pause(a.id, opts);
    setPauseBusy(false);
    onResult(r, true);
  };

  const ids = `steer-${card.key}`;
  const titleId = `${ids}-title`;
  return (
    <section ref={section} tabIndex={-1} class="sw-detail__sec sw-steer" aria-labelledby={titleId} data-testid="steer-composer" data-blocked={blocked ?? undefined}>
      <h4 class="sw-detail__sub" id={titleId}>
        {t('steer.title')}
      </h4>
      <NoteBox
        {...seams}
        targetId={a.id}
        label={fmt('steer.noteLabel', { agent: name })}
        hint={t('steer.hint')}
        blocked={blocked}
        idBase={`${ids}-note`}
        onError={setError}
        testid="steer-form"
      />
      {resend !== null && (
        <NoteBox
          key={resend.n}
          {...seams}
          targetId={MAIN_AGENT_ID}
          label={t('steer.noteLabelResend')}
          hint={t('steer.hintResend')}
          blocked={orchBlocked}
          idBase={`${ids}-resend`}
          initial={resend.text}
          focusOnMount
          onSent={closeResend}
          onCancel={closeResend}
          onError={setError}
          testid="steer-resend-form"
        />
      )}
      <div class="sw-steer__pause">
        <button
          type="button"
          class="sw-btn"
          ref={pauseBtn}
          disabled={blocked !== null}
          aria-disabled={pauseBusy ? 'true' : undefined}
          onClick={() => void togglePause()}
          data-testid="steer-pause"
          aria-describedby={`${ids}-pause-hint`}
        >
          {a.paused ? t('steer.resume') : t('steer.pause')}
        </button>
        <p id={`${ids}-pause-hint`} class="sw-steer__hint" data-testid="steer-pause-hint">
          {a.paused ? t('steer.paused') : t('steer.pauseHint')}
        </p>
      </div>
      {lifts && (
        <p class="sw-steer__lifted" data-testid="pause-lifted">
          <Icon>
            <path d="M5 12.5l4.5 4.5L19 7.5" />
          </Icon>
          <span>{fmt('steer.pauseLiftedLong', { agent: name })}</span>
          <button type="button" class="sw-btn" onClick={() => {
              refocus.current = 'pause';
              dismissPauseNotice(state.session.id, a.id, lifted);
            }}
          >
            {t('steer.dismiss')}
          </button>
        </p>
      )}
      {error !== null && (
        <p class="sw-steer__error" role="alert" data-testid="steer-error">
          <Icon>
            <path d="M12 4l9 16H3z" />
            <path d="M12 10v4M12 17.2v.1" />
          </Icon>
          <span>{t(error)}</span>
        </p>
      )}
      <h5 class="sw-steer__sub">{t('steer.notes')}</h5>
      {a.notes.length === 0 ? (
        <p class="sw-detail__none">{t('steer.notesNone')}</p>
      ) : (
        <ol class="sw-steer__notes" data-testid="steer-notes">
          {a.notes.map((n) => (
            <NoteRow
              key={n.id}
              note={n}
              settled={late.has(n.id)}
              busy={withdrawing === n.id}
              blocked={blocked !== null}
              onWithdraw={(x) => void withdraw(x)}
              onResend={(x) => setResend({ text: x.text, n: ++resendCount.current, from: x.id })}
              setEl={setRowEl}
            />
          ))}
        </ol>
      )}
      <div class="sw-vh" role="status" aria-live="polite" aria-atomic="true" data-testid="steer-announce">
        {announce}
      </div>
    </section>
  );
}
