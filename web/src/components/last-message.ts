// The newest message to each agent, for the footer of its card (FR-30, FR-35). Derived from the
// projection's message ring, never stored, so live, replay, and export show the same thing.
import { get, MAIN_AGENT_ID } from '../state/store';
import type { Message, State } from '../state/types';
import { t } from '../i18n';
import type { LastMessage } from './AgentCard';

/** One walk of the ring, newest first: the newest message per receiver. O(messages). */
export function newestPerReceiver(messages: readonly Message[]): Map<string, Message> {
  const out = new Map<string, Message>();
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i]!;
    if (!out.has(m.to)) out.set(m.to, m);
  }
  return out;
}

/** The sender as a card names it: "Orchestrator" for `main`, else the sender's type, else its id. */
export function senderName(state: State, id: string): string {
  if (id === MAIN_AGENT_ID) return t('crew.orchestrator');
  const type = get(state.agents, id)?.type ?? '';
  return type !== '' ? type : id;
}

/** The footer data for an agent's newest message, or undefined when no message names it as receiver. */
export function lastMessageOf(state: State, newest: ReadonlyMap<string, Message>, agentId: string): LastMessage | undefined {
  const m = newest.get(agentId);
  return m === undefined ? undefined : { from: senderName(state, m.from), kind: m.kind, text: m.text };
}
