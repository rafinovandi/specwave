// Export driver (session-export; FR-70, FR-71; tasks 2.2): the page reads
// its inline data block and drives the shared reducer through the replay
// driver to the final state, which equals the Go projector's golden output.
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { DATA_ID, parseExportData, readExportData, startExport } from './exported';
import { replayActive, replayDriver } from './replay';
import { createStore } from './store';
import type { CrewEvent, State } from './types';

const dir = join(import.meta.dirname, '../../../testdata/sessions');
const EVENTS = '.events.jsonl';
const STATE = '.state.json';
const utf8 = (path: string): string => new TextDecoder('utf-8').decode(readFileSync(path));
const wire = (s: State): unknown => JSON.parse(JSON.stringify(s));

/**
 * The data block as internal/export writes it: the canonical event lines in
 * one object, with '<', '>', '&' as JSON escapes.
 */
function block(lines: string[], content: boolean): string {
  const text = `{"v":0,"content":${content},"events":[${lines.join(',')}]}`;
  return text.replace(/[<>&]/g, (c) => `\\u00${c.charCodeAt(0).toString(16)}`);
}

const sessions = readdirSync(dir)
  .filter((f) => f.endsWith(EVENTS))
  .map((f) => f.slice(0, -EVENTS.length))
  .filter((name) => existsSync(join(dir, name + STATE)))
  .sort();

afterEach(() => {
  replayDriver.get()?.dispose();
  replayDriver.set(null);
  replayActive.set(false);
});

describe('parseExportData', () => {
  it.each([
    ['empty text', ''],
    ['null', null],
    ['the unfilled template marker', '__SPECWAVE_EXPORT_DATA__'],
    ['a JSON array', '[]'],
    ['JSON null', 'null'],
  ])('reads %s as an empty redacted export', (_, text) => {
    expect(parseExportData(text)).toEqual({ content: false, events: [] });
  });

  it('keeps events and skips items that are not events', () => {
    const data = parseExportData('{"content":true,"events":[{"kind":"note"},1,null,{"id":"x"}]}');
    expect(data.content).toBe(true);
    expect(data.events).toEqual([{ kind: 'note' }]);
  });

  it('treats any content value other than true as redacted', () => {
    expect(parseExportData('{"content":"true","events":[]}').content).toBe(false);
    expect(parseExportData('{"content":1,"events":[]}').content).toBe(false);
  });

  it('reads the escaped data block back to the literal text', () => {
    const e = '{"kind":"msg.brief","payload":{"text":"</script><script>alert(1)</script> & more"}}';
    const data = parseExportData(block([e], true));
    expect((data.events[0]!.payload as { text: string }).text).toBe('</script><script>alert(1)</script> & more');
  });

  it('reads the block from the document by its id', () => {
    const el = document.createElement('script');
    el.type = 'application/json';
    el.id = DATA_ID;
    el.textContent = block(['{"kind":"note","payload":{"type":"turn_end"}}'], false);
    document.body.append(el);
    try {
      expect(readExportData(document).events).toHaveLength(1);
    } finally {
      el.remove();
    }
  });
});

describe('startExport', () => {
  it('opens at the final state, paused at the end, read-only', () => {
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    const events = readFileSync(join(dir, 'single-agent.events.jsonl'), 'utf8')
      .split('\n')
      .filter((l) => l.trim() !== '')
      .map((l) => JSON.parse(l) as CrewEvent);
    const driver = startExport({ content: false, events }, store);
    expect(replayActive.get()).toBe(true);
    expect(replayDriver.get()).toBe(driver);
    const v = driver.view.get();
    expect(v.index).toBe(events.length);
    expect(v.playback).toBe('ended');
    expect(store.getState().cursor).toBe(events[events.length - 1]!.id);
  });

  it('Export opens at the end: plays no hand-off, and sets the content flag and the prompt as history', async () => {
    const { exportContent, latestPrompt, trackPrompts } = await import('./command');
    const { createHandoffQueue, feedHandoffs } = await import('./handoffQueue');
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    const queue = createHandoffQueue();
    feedHandoffs(store, queue);
    trackPrompts(store);
    const events: CrewEvent[] = [
      { id: '01', ts: '2026-03-01T10:00:00.000Z', session_id: 's', kind: 'note', agent: { id: 'main' }, payload: { type: 'user_prompt', prompt_len: 12 } },
      { id: '02', ts: '2026-03-01T10:00:01.000Z', session_id: 's', kind: 'agent.spawn', agent: { id: 'qa', parent_id: 'main' }, payload: {} },
      { id: '03', ts: '2026-03-01T10:00:02.000Z', session_id: 's', kind: 'msg.brief', agent: { id: 'main' }, payload: { from: 'main', to: 'qa', text: 'go' } },
    ];
    const driver = startExport({ content: false, events }, store);
    expect(queue.size).toBe(0);
    expect(exportContent.get()).toBe(false);
    expect(latestPrompt.get()).toMatchObject({ id: '01', fresh: false, text: '', len: 12 });
    // Played again, the same events animate by their recorded time.
    driver.seek(0);
    driver.step();
    driver.step();
    expect(queue.drain().map((h) => h.kind)).toEqual(['start']);
    driver.seek(3);
    exportContent.set(null);
    latestPrompt.set(null);
  });

  it('a backward scrub in an export rebuilds the prompt', async () => {
    const { latestPrompt, trackPrompts } = await import('./command');
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    trackPrompts(store);
    const events: CrewEvent[] = [
      { id: '01', ts: '2026-03-01T10:00:00.000Z', session_id: 's', kind: 'note', payload: { type: 'user_prompt', prompt: 'one' } },
      { id: '02', ts: '2026-03-01T10:00:05.000Z', session_id: 's', kind: 'note', payload: { type: 'user_prompt', prompt: 'two' } },
    ];
    const driver = startExport({ content: true, events }, store);
    expect(latestPrompt.get()?.text).toBe('two');
    driver.seek(1);
    expect(latestPrompt.get()).toMatchObject({ text: 'one', fresh: false });
    driver.seek(0);
    expect(latestPrompt.get()).toBeNull();
    latestPrompt.set(null);
  });

  it('an empty export shows the empty state', () => {
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    const driver = startExport({ content: false, events: [] }, store);
    expect(driver.view.get().total).toBe(0);
    expect(store.getState().cursor).toBe('');
  });
});

describe('golden sessions through the export data block (task 2.2)', () => {
  it('finds the shared set', () => {
    expect(sessions.length).toBeGreaterThanOrEqual(17);
  });

  it.each(sessions)('%s: final state equals the projector golden output', (name) => {
    const lines = utf8(join(dir, name + EVENTS))
      .split('\n')
      .filter((l) => l.trim() !== '');
    const data = parseExportData(block(lines, true));
    expect(data.events).toHaveLength(lines.length);
    const store = createStore({ schedule: (cb) => queueMicrotask(cb) });
    startExport(data, store);
    expect(wire(store.getState())).toEqual(JSON.parse(utf8(join(dir, name + STATE))));
  });
});

describe('export entry', () => {
  it('imports every stylesheet the dashboard entry does, except the bundled fonts', () => {
    const src = join(import.meta.dirname, '..');
    const css = (file: string): string[] =>
      [...readFileSync(join(src, file), 'utf8').matchAll(/^import '(\.\/[^']+\.css)';$/gm)].map((m) => m[1]!);
    const dashboard = css('main.tsx').filter((f) => f !== './styles/fonts.css');
    const exported = css('export.tsx');
    expect(exported).not.toContain('./styles/fonts.css');
    for (const f of dashboard) expect(exported).toContain(f);
  });
});
