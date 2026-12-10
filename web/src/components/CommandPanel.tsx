import { useEffect, useMemo, useRef } from 'preact/hooks';
import { t, tn, useLang } from '../i18n';
import { exportContent, latestPrompt, noticeKind, promptView, startedAfter, type Started } from '../state/command';
import { handoffs, type HandoffQueue } from '../state/handoffQueue';
import { useObservable } from '../state/hooks';
import type { Observable } from '../state/observable';
import { MAIN_AGENT_ID } from '../state/store';
import type { PromptNotice } from '../state/command';
import type { State } from '../state/types';
import './command.css';
import { displayStatus } from './crew-model';
import { Icon } from './icons';
import { clock } from './messageText';
import { StatusBadge } from './StatusBadge';

/** The prompt types into the pill over at most this long. */
export const TYPE_MS = 900;
const PRESS_MS = 160;
const WIRE_MS = 300;
const POP_MS = 200;

const reduced = (): boolean =>
  typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;

const nameOf = (s: Started): string => (s.agent !== null ? (s.agent.type !== '' ? s.agent.type : s.agent.id) : s.run!.name !== '' ? s.run!.name : s.run!.run_id);

/** The first letter of a name, for the decorative badge (a code point, so an emoji is whole). */
const initial = (name: string): string => (Array.from(name.trim())[0] ?? '?').toUpperCase();

const SendIcon = () => (
  <Icon>
    <path d="M4 12l16-7-6 15-2.5-6z" />
    <path d="M11.5 14L20 5" />
  </Icon>
);

type Props = {
  /** The session on screen; the panel shows only a prompt of this session. */
  state: State;
  /** Where the latest prompt comes from; default the dashboard's. */
  source?: Observable<PromptNotice | null>;
  /** Where the orchestrator's light goes to play; default the dashboard's queue. */
  queue?: HandoffQueue;
};

/**
 * The command panel (FR-45): the latest prompt the user sent to the orchestrator, as text in a prompt pill with its
 * time, and the agents and workflow runs the orchestrator started after it, each with its status as a word and an
 * icon. A new prompt plays once: it types into the pill, the send button presses, the orchestrator's card lights,
 * and each started agent's dashed wire and entry reveal as it starts. History, and reduced motion, show the final
 * frame. The prompt and every agent name are text nodes (SEC-09); nothing here takes focus or is stored.
 */
export function CommandPanel({ state, source = latestPrompt, queue = handoffs }: Props) {
  useLang();
  const prompt = useObservable(source);
  const content = useObservable(exportContent);
  const shown = prompt !== null && prompt.session === state.session.id ? prompt : null;
  const started = useMemo(() => startedAfter(state, shown === null ? null : shown.ts), [state.agents, state.workflows, shown?.ts]);

  const text = useRef<HTMLSpanElement>(null);
  const send = useRef<HTMLSpanElement>(null);
  const entries = useRef(new Map<string, HTMLElement>());
  // The prompt the one-time illustration was played for, and the entries already shown for it.
  const played = useRef('');
  const seen = useRef(new Set<string>());
  const live = useRef(false);

  const promptId = shown?.id ?? '';
  const fresh = shown?.fresh ?? false;
  useEffect(() => {
    // No prompt on screen (a scrub back before it, or a new session): the next one, even with the same id, plays again.
    if (promptId === '') {
      played.current = '';
      return;
    }
    // A seek or a catch-up marked the prompt as history: nothing more plays for it (FR-72).
    if (!fresh) live.current = false;
    if (played.current === promptId) return;
    played.current = promptId;
    seen.current = new Set(started.items.map((s) => s.id));
    live.current = false;
    const el = text.current;
    if (!fresh || reduced() || typeof el?.animate !== 'function') return;
    live.current = true;
    const chars = Math.max(1, Array.from(el.textContent ?? '').length);
    const type = Math.min(TYPE_MS, chars * 30);
    el.animate([{ clipPath: 'inset(0 100% 0 0)' }, { clipPath: 'inset(0 0 0 0)' }], { duration: type, easing: `steps(${Math.min(chars, 40)}, end)`, fill: 'backwards' });
    send.current?.animate?.([{ transform: 'scale(1)' }, { transform: 'scale(0.84)' }, { transform: 'scale(1)' }], { duration: PRESS_MS, delay: type });
    // The orchestrator's card lights as the prompt is sent.
    const timer = setTimeout(() => queue.push({ id: `prompt-${promptId}`, kind: 'prompt', from: MAIN_AGENT_ID, to: MAIN_AGENT_ID, via: '', ts: 0 }), type);
    return () => clearTimeout(timer);
  }, [promptId, fresh]);

  // An agent that starts after a fresh prompt reveals its own wire and entry; the rest of the panel stays as it is.
  useEffect(() => {
    for (const s of started.items) {
      if (seen.current.has(s.id)) continue;
      seen.current.add(s.id);
      if (!live.current || reduced()) continue;
      const li = entries.current.get(s.id);
      if (typeof li?.animate !== 'function') continue;
      li.animate([{ opacity: 0, transform: 'translateY(6px)' }, { opacity: 1, transform: 'translateY(0)' }], { duration: POP_MS, easing: 'ease-out', fill: 'backwards' });
      li.querySelector<HTMLElement>('.sw-command__wire')?.animate?.([{ clipPath: 'inset(0 100% 0 0)' }, { clipPath: 'inset(0 0 0 0)' }], { duration: WIRE_MS, easing: 'ease-out', fill: 'backwards' });
    }
  }, [started]);

  const titleId = 'command-title';
  let body;
  if (shown === null) {
    body = (
      <p class="sw-command__empty" data-testid="command-empty">
        {t('command.empty')}
      </p>
    );
  } else {
    const kind = noticeKind(shown, content);
    const view = promptView(shown.text);
    const time = clock(shown.ts);
    body = (
      <>
        <div class="sw-command__prompt">
          <div class="sw-command__pill" data-testid="command-pill">
            {kind === 'text' ? (
              <span class="sw-command__body" ref={text}>
                {view.command !== '' && (
                  <span class="sw-command__token" data-testid="command-token">
                    {view.command}
                  </span>
                )}
                {view.text !== '' && (
                  <span class="sw-command__text" data-testid="command-text">
                    {view.text}
                  </span>
                )}
              </span>
            ) : (
              <span class="sw-command__body sw-command__body--notice" ref={text} data-testid="command-notice">
                {kind === 'notStored' ? tn('command.notStored', shown.len ?? 0) : kind === 'notInExport' ? t('command.notInExport') : t('command.unavailable')}
              </span>
            )}
            {shown.ts !== null && time !== '' && (
              <time class="sw-command__time" dateTime={shown.ts} data-testid="command-time">
                <span class="sw-vh">{t('command.sent')} </span>
                {time}
              </time>
            )}
          </div>
          <span class="sw-command__send" ref={send} aria-hidden="true">
            <SendIcon />
          </span>
        </div>
        {started.items.length === 0 ? (
          <p class="sw-command__none" data-testid="command-none">
            {t('command.none')}
          </p>
        ) : (
          <ul class="sw-command__list" aria-label={t('command.started')} data-testid="command-started">
            {started.items.map((s) => {
              const name = nameOf(s);
              return (
                <li
                  key={s.id}
                  class="sw-command__entry"
                  data-testid="command-entry"
                  ref={(el: HTMLElement | null) => {
                    if (el === null) entries.current.delete(s.id);
                    else entries.current.set(s.id, el);
                  }}
                >
                  <span class="sw-command__wire" aria-hidden="true" />
                  <span class="sw-command__badge" aria-hidden="true">
                    {initial(name)}
                  </span>
                  <span class="sw-command__name">
                    {s.run !== null && <span class="sw-command__kind">{t('command.run')} </span>}
                    {name}
                  </span>
                  <StatusBadge status={s.agent !== null ? displayStatus(s.agent) : s.run!.status} />
                </li>
              );
            })}
            {started.more > 0 && (
              <li class="sw-command__more" data-testid="command-more">
                {tn('command.more', started.more)}
              </li>
            )}
          </ul>
        )}
      </>
    );
  }

  return (
    <div class="sw-command" role="group" aria-labelledby={titleId} data-testid="command-panel">
      <h3 class="sw-command__title" id={titleId}>
        {t('command.title')}
      </h3>
      {body}
    </div>
  );
}
