import { useLayoutEffect } from 'preact/hooks';
import { t, type MessageKey } from '../i18n';
import { get } from '../state/store';
import type { Agent, Message, State } from '../state/types';
import { cardName, linkWord } from './AgentCard';
import { ContextMeter } from './ContextMeter';
import { displayStatus, type Card } from './crew-model';
import { fmt, formatClock, formatCount, formatDuration } from './format';
import { CloseIcon } from './icons';
import { meterPercent, meterVisible } from './meter';
import { StatusBadge } from './StatusBadge';
import { SteerComposer } from './SteerComposer';
import { WorktreeDetail } from './WorktreeLabel';

const KIND_KEYS: Record<string, MessageKey> = {
  'msg.brief': 'msgkind.msg.brief',
  'msg.report': 'msgkind.msg.report',
  'msg.relay': 'msgkind.msg.relay',
  'msg.followup': 'msgkind.msg.followup',
  'msg.resume': 'msgkind.msg.resume',
  'msg.error': 'msgkind.msg.error',
};

/** How many of an agent's latest messages the panel lists (FR-35). */
export const LATEST_MESSAGES = 5;

/** The newest messages sent by or to any of the agents, oldest first. */
export function latestMessages(state: State, ids: ReadonlySet<string>, n = LATEST_MESSAGES): Message[] {
  const out: Message[] = [];
  for (let i = state.messages.length - 1; i >= 0 && out.length < n; i--) {
    const m = state.messages[i]!;
    if (ids.has(m.from) || ids.has(m.to)) out.push(m);
  }
  return out.reverse();
}

type Props = {
  card: Card;
  state: State;
  /** The parent card, or null for the orchestrator and for a card with no parent. */
  parent: Card | null;
  onClose: () => void;
  /** The drawer element, so the canvas can move focus into it. */
  panelRef: { current: HTMLDialogElement | null };
  /** Narrow window: a modal sheet (`showModal`), else a non-modal drawer (`show`). */
  modal?: boolean;
};

function Row({ label, children }: { label: string; children: preact.ComponentChildren }) {
  return (
    <>
      <dt>{label}</dt>
      <dd>{children}</dd>
    </>
  );
}

function Time({ iso, fallback }: { iso: string | null; fallback: string }) {
  const clock = formatClock(iso);
  return clock === '' || iso === null ? <>{fallback}</> : <time dateTime={iso}>{clock}</time>;
}

/** The meter, and the figures it stands for when the window is known (an unknown window already shows the count). */
function tokenUsage(a: Agent) {
  if (!meterVisible(a.peak_context)) return <>{t('detail.tokensNone')}</>;
  return (
    <>
      <ContextMeter peak={a.peak_context} window={a.context_window} />
      {a.context_window > 0 && (
        <span class="sw-detail__figs">
          {fmt('meter.of', { peak: formatCount(a.peak_context), window: formatCount(a.context_window), pct: meterPercent(a.peak_context, a.context_window) })}
        </span>
      )}
    </>
  );
}

/**
 * The agent detail drawer for one card (FR-35, ADR-080): a `dialog` named by
 * the agent. It shows role, model, parent, timing, tasks, token usage, the
 * worktree (FR-75; per run in a run group's member list), the note box, and the
 * latest messages. Wide windows get a non-modal drawer (`show`), so the canvas
 * stays usable; at 560 px or less it is a modal sheet (`showModal`). Focus moves
 * into it on Enter and Escape closes it (the canvas returns focus to the card).
 * It is unmounted when closed. All agent text is a text node.
 */
export function AgentDetail({ card, state, parent, onClose, panelRef, modal = false }: Props) {
  const a = card.agent;
  const name = cardName(card);
  const ids = new Set(card.members.map((m) => m.id));
  const messages = latestMessages(state, ids);
  const change = card.isRoot ? undefined : get(state.changes, a.change_id);
  const changeName = card.isRoot ? '' : a.change_id === '' ? t('crew.unassigned') : (change?.title || a.change_id);
  const tasks =
    change !== undefined && change.total_tasks > 0
      ? fmt('detail.tasksValue', { done: change.completed_tasks, total: change.total_tasks, change: changeName })
      : t('detail.tasksNone');
  // A run group spans several runs: the span is the earliest start to the latest end.
  const starts = card.members.map((m) => m.started_at).filter((x): x is string => x !== null).sort();
  const started = starts[0] ?? null;
  const open = card.members.some((m) => m.ended_at === null);
  const ended = open ? null : (card.members.map((m) => m.ended_at).filter((x): x is string => x !== null).sort().pop() ?? null);
  const titleId = `detail-${card.key}-name`;

  // Opens the dialog in the mode the window calls for; a change of mode closes and reopens it in place, keeping focus inside it.
  useLayoutEffect(() => {
    const el = panelRef.current;
    if (el === null) return;
    const before = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    try {
      if (el.open) el.close();
      if (modal) el.showModal();
      else el.show();
    } catch {
      // Fail open: without dialog support the drawer is still a visible block, only the modal behaviour is lost.
      el.setAttribute('open', '');
    }
    // `show()` moves focus into the dialog; a pointer open must leave it where it was (the canvas takes it in on Enter).
    const back = !modal || (before !== null && el.contains(before));
    if (back && before !== null && before.isConnected && before !== document.body && document.activeElement !== before) before.focus({ preventScroll: true });
  }, [modal, panelRef]);

  return (
    <dialog
      class="sw-detail"
      aria-labelledby={titleId}
      tabindex={-1}
      ref={panelRef}
      data-testid="agent-detail"
      data-agent={a.id}
      data-mode={modal ? 'sheet' : 'drawer'}
      onCancel={(e) => {
        // Escape on a modal sheet: the same close as the key handler and the button.
        e.preventDefault();
        onClose();
      }}
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.preventDefault();
          e.stopPropagation();
          onClose();
        }
      }}
    >
      <div class="sw-detail__top">
        <p class="sw-detail__eyebrow">{t('detail.title')}</p>
        <button type="button" class="sw-btn sw-detail__close" aria-label={t('detail.close')} onClick={onClose}>
          <CloseIcon />
        </button>
      </div>
      <div class="sw-detail__head">
        <h3 class="sw-detail__name" id={titleId}>
          {name}
        </h3>
        <StatusBadge status={displayStatus(a)} />
      </div>
      <dl class="sw-detail__list">
        <Row label={t('detail.role')}>{card.isRoot ? t('crew.orchestrator') : a.type !== '' ? a.type : a.id}</Row>
        <Row label={t('detail.model')}>{a.model !== '' ? a.model : t('detail.modelUnknown')}</Row>
        {!card.isRoot && <Row label={t('detail.change')}>{changeName}</Row>}
        <Row label={t('detail.parent')}>
          {parent === null ? t('detail.parentNone') : fmt('detail.parentLink', { parent: cardName(parent), link: linkWord(card.link) })}
        </Row>
        <Row label={t('detail.started')}>
          <Time iso={started} fallback={t('detail.notStarted')} />
        </Row>
        <Row label={t('detail.ended')}>
          <Time iso={ended} fallback={t('detail.notEnded')} />
        </Row>
        {formatDuration(started, ended) !== '' && <Row label={t('detail.duration')}>{formatDuration(started, ended)}</Row>}
        {!card.isRoot && <Row label={t('detail.tasks')}>{tasks}</Row>}
        <Row label={t('detail.tokens')}>{tokenUsage(a)}</Row>
        {card.runs > 1 && <Row label={t('detail.runs')}>{card.runs}</Row>}
        {card.members.length <= 1 && a.worktree !== '' && (
          <Row label={t('detail.worktree')}>
            <WorktreeDetail agent={a} />
          </Row>
        )}
      </dl>
      {card.workflow === null && <SteerComposer key={`${state.session.id}\u0000${card.agent.id}`} card={card} state={state} />}
      {card.members.length > 1 && (
        <section class="sw-detail__sec" aria-labelledby={`${titleId}-members`}>
          <h4 class="sw-detail__sub" id={`${titleId}-members`}>
            {t('detail.members')}
          </h4>
          <ul class="sw-detail__members" data-testid="detail-members">
            {card.members.map((m) => (
              <li key={m.id}>
                <StatusBadge status={displayStatus(m)} />
                <span class="sw-detail__mid">{m.id}</span>
                {m.worktree !== '' && <WorktreeDetail agent={m} testId="detail-member-worktree" />}
              </li>
            ))}
          </ul>
        </section>
      )}
      <section class="sw-detail__sec" aria-labelledby={`${titleId}-messages`}>
        <h4 class="sw-detail__sub" id={`${titleId}-messages`}>
          {t('detail.messages')}
        </h4>
        {messages.length === 0 ? (
          <p class="sw-detail__none">{t('detail.messagesNone')}</p>
        ) : (
          <ol class="sw-detail__msgs" data-testid="detail-messages">
            {messages.map((m) => (
              <li key={m.id}>
                <span class="sw-detail__mk">
                  {fmt('detail.message', { kind: KIND_KEYS[m.kind] !== undefined ? t(KIND_KEYS[m.kind]!) : m.kind, from: m.from, to: m.to })}
                </span>
                <p class="sw-detail__txt">{m.text}</p>
              </li>
            ))}
          </ol>
        )}
      </section>
    </dialog>
  );
}
