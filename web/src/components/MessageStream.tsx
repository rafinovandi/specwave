import { useEffect, useMemo, useState } from 'preact/hooks';
import { t } from '../i18n';
import { feedHandoffs, handoffs, toHandoff, type HandoffQueue } from '../state/handoffQueue';
import { useStoreState } from '../state/hooks';
import { liveStore } from '../state/live';
import { useSelected, type Selection } from '../state/selection';
import { defaultChange, listMessages } from '../state/messages';
import type { Store } from '../state/store';
import type { Message } from '../state/types';
import './stream.css';
import { EmptyState } from './EmptyState';
import { HandoffSpark } from './HandoffSpark';
import { StreamIcon } from './icons';
import { clock, kindWord } from './messageText';
import { ArrowIcon, KindIcon, shortKind } from './messageIcons';
import { Region } from './Region';

type Props = {
  /** Where messages come from; default is the dashboard's live store. */
  store?: Store;
  /** Where hand-offs go to play; default is the dashboard's queue. */
  queue?: HandoffQueue;
  /** The change whose messages show alone; "" is Unassigned. Default: the selection, with the Unassigned messages beside it (FR-25), else the change of the newest message (see defaultChange). */
  changeId?: string | undefined;
  /** Where the user's pick is kept; default is the dashboard's selection. */
  source?: Selection;
};

const HINT_ID = 'stream-replay-hint';

/**
 * Message stream (FR-42 to FR-44, FR-80): the selected change's briefs,
 * reports, relays, follow-ups, resumes, and errors, newest first, at most 150
 * in the DOM. Each shows its kind as a word and an icon, sender, receiver,
 * time, and the projection's body as text (SEC-09: no markup, no markdown).
 * Click or Enter on a message plays its hand-off again; arrow keys move
 * between messages. The hand-off spark itself is HandoffSpark.
 */
export function MessageStream({ store = liveStore, queue = handoffs, changeId, source }: Props) {
  const title = t('stream.title');
  const state = useStoreState(store);
  const [focused, setFocused] = useState('');

  // New messages in the store become hand-offs for HandoffSpark to play.
  useEffect(() => feedHandoffs(store, queue), [store, queue]);

  const selected = useSelected(store, source).id;
  const change = changeId ?? selected ?? defaultChange(state);
  // Following the selection, the messages with no change show beside the change's own (FR-25, FR-33).
  const withUnassigned = changeId === undefined && selected !== null;
  const items = useMemo(() => listMessages(state, change, undefined, withUnassigned), [state.messages, change, withUnassigned]);
  // One item is in the tab order: the one last focused, else the newest.
  const tabbable = items.some((m) => m.id === focused) ? focused : (items[0]?.id ?? '');

  const replay = (m: Message): void => queue.push(toHandoff(m));

  const onKeyDown = (ev: KeyboardEvent, m: Message, index: number): void => {
    if (ev.altKey || ev.ctrlKey || ev.metaKey || ev.shiftKey) return;
    if (ev.key === 'Enter') {
      ev.preventDefault();
      replay(m);
      return;
    }
    let next = -1;
    if (ev.key === 'ArrowDown') next = Math.min(index + 1, items.length - 1);
    else if (ev.key === 'ArrowUp') next = Math.max(index - 1, 0);
    else if (ev.key === 'Home') next = 0;
    else if (ev.key === 'End') next = items.length - 1;
    if (next < 0) return;
    ev.preventDefault();
    const rows = (ev.currentTarget as HTMLElement).parentElement?.children;
    (rows?.[next] as HTMLElement | undefined)?.focus();
  };

  return (
    <Region id="stream" index="07" title={title} className="sw-region--stream">
      {items.length === 0 ? (
        <EmptyState id="stream" icon={<StreamIcon />} title={t('stream.empty')} hint={t('stream.hint')} region={title} />
      ) : (
        <>
          <p id={HINT_ID} class="sw-vh">
            {t('stream.replay')}
          </p>
          <ul class="sw-stream" aria-label={t('stream.list')} data-testid="message-list">
            {items.map((m, i) => (
              <li
                key={m.id}
                class="sw-msg"
                data-testid="message"
                data-kind={shortKind(m.kind)}
                tabIndex={m.id === tabbable ? 0 : -1}
                aria-describedby={HINT_ID}
                onFocus={() => setFocused(m.id)}
                onClick={() => replay(m)}
                onKeyDown={(ev) => onKeyDown(ev, m, i)}
              >
                <div class="sw-msg__head">
                  <span class="sw-msg__kind">
                    <KindIcon kind={m.kind} />
                    <span class="sw-msg__word">{kindWord(m.kind)}</span>
                  </span>
                  <span class="sw-msg__route">
                    <span class="sw-vh">{t('stream.from')}: </span>
                    <span class="sw-msg__agent" data-testid="message-from">
                      {m.from}
                    </span>
                    <ArrowIcon />
                    <span class="sw-vh">{t('stream.to')}: </span>
                    <span class="sw-msg__agent" data-testid="message-to">
                      {m.to}
                    </span>
                    {m.via !== '' && (
                      <span class="sw-msg__via" data-testid="message-via">
                        {t('stream.via')} {m.via}
                      </span>
                    )}
                  </span>
                  {m.ts !== null && (
                    <time class="sw-msg__time" dateTime={m.ts}>
                      {clock(m.ts)}
                    </time>
                  )}
                </div>
                {m.text !== '' && (
                  <p class="sw-msg__body" data-testid="message-body">
                    {m.text}
                  </p>
                )}
                {m.truncated && (
                  <p class="sw-msg__trunc" data-testid="message-truncated">
                    {t('stream.truncated')}
                  </p>
                )}
              </li>
            ))}
          </ul>
        </>
      )}
      <HandoffSpark queue={queue} />
    </Region>
  );
}
