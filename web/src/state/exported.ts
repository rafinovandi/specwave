// The export driver (add-html-export, FR-70; ARCHITECTURE §12, "one reducer,
// three drivers"). An exported page carries the session's events inline in
// a JSON data block, written by the server (internal/export) in canonical
// form. This module reads that block and hands the events to the replay
// driver, which feeds the same store.ts reducer as the live view; the page
// opens at the final state, paused, and the replay controls play it again.
// Nothing here makes a network request (NFR-10).
import { exportContent } from './command';
import { connection, liveStore, onReplaySeek } from './live';
import { createReplay, replayActive, replayDriver, type Replay } from './replay';
import type { Store } from './store';
import type { CrewEvent } from './types';

/** The id of the data block in export.html. */
export const DATA_ID = 'specwave-export';

/** What the data block holds. */
export interface ExportData {
  /** True when the export was made with content included (FR-71). */
  content: boolean;
  events: CrewEvent[];
}

const isEvent = (e: unknown): e is CrewEvent =>
  e !== null && typeof e === 'object' && typeof (e as { kind?: unknown }).kind === 'string';

/**
 * Parses the data block's text. Anything unreadable gives no events and no
 * content flag, so the page shows an empty, redacted session rather than
 * failing; an item that is not an event is skipped, as a recording skips a
 * damaged line.
 */
export function parseExportData(text: string | null | undefined): ExportData {
  let raw: unknown;
  try {
    raw = JSON.parse(text ?? '');
  } catch {
    return { content: false, events: [] };
  }
  if (raw === null || typeof raw !== 'object') return { content: false, events: [] };
  const { content, events } = raw as { content?: unknown; events?: unknown };
  return {
    content: content === true,
    events: Array.isArray(events) ? events.filter(isEvent) : [],
  };
}

/** Reads the data block of doc. */
export function readExportData(doc: Document): ExportData {
  return parseExportData(doc.getElementById(DATA_ID)?.textContent);
}

/**
 * Drives store with the export's events through the replay driver and shows
 * the final state, paused. Approval, note, and pause actions are not
 * offered (replayActive), as in a replay.
 */
export function startExport(data: ExportData, store: Store = liveStore): Replay {
  replayActive.set(true);
  // A default export has no prompt text, which the command panel says apart from a prompt that was never stored.
  exportContent.set(data.content);
  const driver = createReplay({ store, events: data.events, onSeek: onReplaySeek });
  driver.seek(data.events.length);
  replayDriver.set(driver);
  return driver;
}

/** Starts the exported dashboard from the page's data block; returns what it read. */
export function startDashboardExport(doc: Document = document): ExportData {
  const data = readExportData(doc);
  startExport(data);
  connection.set({ state: 'connected', reason: '' });
  return data;
}
