// Test helpers for the message stream: msg.* events and a store that notifies at once.
import { createStore, type Store } from '../state/store';
import type { CrewEvent } from '../state/types';

/** A sortable 26-character id for the nth event. */
export const eid = (n: number): string => String(n).padStart(26, '0');

export interface MsgOptions {
  from?: string;
  to?: string;
  via?: string;
  change?: string;
  text?: string;
  /** Milliseconds since the epoch; default a fixed time. */
  at?: number;
}

const BASE = Date.UTC(2026, 10, 30, 3, 14, 15, 0);

export function msgEvent(n: number, kind: string, o: MsgOptions = {}): CrewEvent {
  return {
    id: eid(n),
    ts: new Date(o.at ?? BASE + n * 1000).toISOString(),
    kind: `msg.${kind}`,
    change_id: o.change ?? '',
    agent: { id: o.from ?? 'main' },
    payload: { from: o.from ?? 'main', to: o.to ?? 'explore-1', via: o.via ?? '', text: o.text ?? `text ${n}` },
  };
}

/** A store whose subscribers hear every change at once, so a test needs no frame timing. */
export const syncStore = (): Store => createStore({ schedule: (cb) => cb() });
