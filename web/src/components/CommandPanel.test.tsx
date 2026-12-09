import { act, render, screen, within } from '@testing-library/preact';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { chooseLang } from '../i18n';
import { exportContent, noticeOf, type PromptNotice } from '../state/command';
import { createHandoffQueue } from '../state/handoffQueue';
import { createObservable } from '../state/observable';
import type { CrewEvent, State } from '../state/types';
import { agent, stateOf, workflow } from '../test/crew';
import { emulateReducedMotion } from '../test/dom';
import { CommandPanel } from './CommandPanel';

// command-panel › every requirement (task 4.2; FR-45, FR-84, FR-85, SEC-09, NFR-09).
const T = '2026-11-30T10:00:00.000Z';
const at = (s: number) => new Date(Date.parse(T) + s * 1000).toISOString();
const note = (text: string, extra: Partial<PromptNotice> = {}): PromptNotice => ({ session: 's1', id: 'p1', ts: T, text, len: Array.from(text).length, fresh: false, ...extra });

const withSession = (state: State, id = 's1'): State => ({ ...state, session: { ...state.session, id } });
const crew = (...rest: ReturnType<typeof agent>[]): State => withSession(stateOf({ agents: [agent('main'), ...rest] }));

/** Records every element.animate call, as the Web Animations API is not in the test DOM. */
interface Anim {
  el: Element;
  frames: Keyframe[];
  options: KeyframeAnimationOptions;
}
let anims: Anim[] = [];
const proto = Element.prototype as unknown as { animate?: unknown };
const original = proto.animate;
beforeEach(() => {
  anims = [];
  proto.animate = function (this: Element, frames: Keyframe[], options: KeyframeAnimationOptions) {
    anims.push({ el: this, frames, options });
    return { finished: Promise.resolve(), cancel() {} };
  };
});
afterEach(() => {
  proto.animate = original;
  exportContent.set(null);
});

const setup = (n: PromptNotice | null, state: State = crew()) => {
  const source = createObservable<PromptNotice | null>(n);
  const queue = createHandoffQueue();
  const view = render(<CommandPanel state={state} source={source} queue={queue} />);
  return { source, queue, view };
};

describe('CommandPanel content', () => {
  it('Prompt sent: shows the text in the pill with the time, under a visible heading, as a labelled group', () => {
    setup(note('Fix the login bug'));
    const group = screen.getByRole('group', { name: 'Latest command' });
    expect(within(group).getByRole('heading', { level: 3 }).textContent).toBe('Latest command');
    expect(screen.getByTestId('command-text').textContent).toBe('Fix the login bug');
    expect(screen.getByTestId('command-time').textContent).toMatch(/Sent\s*\d{2}:\d{2}:\d{2}/);
    expect(screen.getByTestId('command-time').getAttribute('datetime')).toBe(T);
  });

  it('Slash command: the command is its own token before the text', () => {
    setup(note('/openspec-apply add-dark-mode'));
    expect(screen.getByTestId('command-token').textContent).toBe('/openspec-apply');
    expect(screen.getByTestId('command-text').textContent).toBe('add-dark-mode');
  });

  it('Long prompt: first 120 code points, then an ellipsis', () => {
    setup(note('x'.repeat(300)));
    expect(screen.getByTestId('command-text').textContent).toBe('x'.repeat(120) + '…');
  });

  it('Markup in a prompt: stays literal, no element is created, no link', () => {
    const raw = '<img src=x onerror=alert(1)> **bold** https://example.test/a';
    setup(note(raw));
    const pill = screen.getByTestId('command-pill');
    expect(screen.getByTestId('command-text').textContent).toBe(raw);
    expect(pill.querySelector('img, b, strong, a, script')).toBeNull();
  });

  it('Secret in a prompt: shows the masked text the server sent', () => {
    setup(note('use key [redacted] here'));
    expect(screen.getByTestId('command-text').textContent).toBe('use key [redacted] here');
  });

  it('Capture off: no text, says it was not stored with the length', () => {
    setup(note('', { len: 42 }));
    expect(screen.getByTestId('command-notice').textContent).toBe('Prompt text not stored (42 characters)');
    expect(screen.queryByTestId('command-text')).toBeNull();
  });

  it('Default export: says the text is not in this export, and shows none', () => {
    exportContent.set(false);
    setup(note('', { len: null }));
    expect(screen.getByTestId('command-notice').textContent).toBe('Prompt text is not in this export');
  });

  it('Export with content: shows the masked text as in the live view', () => {
    exportContent.set(true);
    setup(note('Add dark mode'));
    expect(screen.getByTestId('command-text').textContent).toBe('Add dark mode');
  });

  it('says the text is not available when it is neither stored nor an export', () => {
    setup(note('', { len: null }));
    expect(screen.getByTestId('command-notice').textContent).toBe('Prompt text not available');
  });

  it('Fresh page: shows the empty-state line and no pill or agent list', () => {
    setup(null);
    expect(screen.getByTestId('command-empty').textContent).toContain('No prompt seen yet');
    expect(screen.queryByTestId('command-pill')).toBeNull();
    expect(screen.queryByTestId('command-started')).toBeNull();
  });

  it('Another session: shows the empty state, not the earlier session\'s prompt', () => {
    setup(note('earlier'), withSession(crew(), 's2'));
    expect(screen.getByTestId('command-empty')).toBeTruthy();
    expect(screen.queryByText('earlier')).toBeNull();
  });

  it('Newer prompt: shows the second prompt only', () => {
    const { source } = setup(note('first'));
    act(() => source.set(note('second', { id: 'p2' })));
    expect(screen.queryByText('first')).toBeNull();
    expect(screen.getByTestId('command-text').textContent).toBe('second');
  });

  it('reads a prompt from a user_prompt note event end to end', () => {
    const e: CrewEvent = { id: '01', ts: T, session_id: 's1', kind: 'note', payload: { type: 'user_prompt', prompt: 'Hello', prompt_len: 5 } };
    setup(noticeOf(e, false));
    expect(screen.getByTestId('command-text').textContent).toBe('Hello');
  });
});

describe('CommandPanel started agents', () => {
  it('Three agents started: lists them in order, each with its status word and icon', () => {
    const state = crew(
      agent('backend-engineer', { started_at: at(1), status: 'done' }),
      agent('frontend-engineer', { started_at: at(2) }),
      agent('qa-engineer', { started_at: at(3) }),
    );
    setup(note('go'), state);
    const entries = screen.getAllByTestId('command-entry');
    expect(entries.map((e) => within(e).getByText(/engineer/).textContent)).toEqual(['backend-engineer', 'frontend-engineer', 'qa-engineer']);
    expect(entries.map((e) => within(e).getByTestId('status-badge').textContent)).toEqual(['Done', 'Running', 'Running']);
    for (const e of entries) expect(e.querySelector('svg')).not.toBeNull();
  });

  it('Many agents: lists the first 8 and "+4 more"', () => {
    const many = Array.from({ length: 12 }, (_, i) => agent(`a${String(i).padStart(2, '0')}`, { started_at: at(i + 1) }));
    setup(note('go'), crew(...many));
    expect(screen.getAllByTestId('command-entry')).toHaveLength(8);
    expect(screen.getByTestId('command-more').textContent).toBe('+4 more');
  });

  it('Agents of an earlier prompt: an agent started before the prompt is not listed', () => {
    setup(note('go'), crew(agent('early', { started_at: at(-5) }), agent('late', { started_at: at(5) })));
    expect(screen.getAllByTestId('command-entry')).toHaveLength(1);
    expect(screen.queryByText('early')).toBeNull();
  });

  it('Nothing started yet: says no agent has started yet', () => {
    setup(note('go'));
    expect(screen.getByTestId('command-none').textContent).toBe('No agent has started yet.');
  });

  it('lists a workflow run the orchestrator launched, with its status', () => {
    const state = withSession(stateOf({ agents: [agent('main')], workflows: [workflow('r1', [], { name: 'review', started_at: at(2), status: 'failed' })] }));
    setup(note('go'), state);
    const e = screen.getByTestId('command-entry');
    expect(e.textContent).toContain('Workflow run review');
    expect(within(e).getByTestId('status-badge').textContent).toBe('Failed');
  });

  it('shows agent names as text, never as markup', () => {
    setup(note('go'), crew(agent('<b>x</b>', { type: '<i>t</i>', started_at: at(1) })));
    expect(screen.getByTestId('command-entry').querySelector('b, i')).toBeNull();
    expect(screen.getByTestId('command-entry').textContent).toContain('<i>t</i>');
  });
});

describe('CommandPanel accessibility', () => {
  it('Keyboard only: nothing in the panel takes focus', () => {
    setup(note('go'), crew(agent('a', { started_at: at(1) })));
    const panel = screen.getByTestId('command-panel');
    expect(panel.querySelectorAll('button, a, input, select, textarea, [tabindex]')).toHaveLength(0);
  });

  it('Screen reader: the decorative send button, wires, and initials are hidden', () => {
    setup(note('go'), crew(agent('a', { started_at: at(1) })));
    const panel = screen.getByTestId('command-panel');
    for (const el of panel.querySelectorAll('.sw-command__send, .sw-command__wire, .sw-command__badge')) expect(el.closest('[aria-hidden="true"]')).not.toBeNull();
    expect(screen.getByRole('list', { name: 'Started after this prompt' })).toBeTruthy();
  });

  it('Language switch: the heading, empty state, notices, and status words are Indonesian; text and names stay', () => {
    const { source } = setup(note('go to work'), crew(agent('qa-engineer', { started_at: at(1) })));
    chooseLang('id');
    // The language switch re-renders the panel.
    act(() => source.set(note('go to work', { id: 'p1' })));
    expect(screen.getByRole('heading', { level: 3 }).textContent).toBe('Perintah terbaru');
    expect(screen.getByTestId('command-text').textContent).toBe('go to work');
    expect(screen.getByTestId('command-entry').textContent).toContain('qa-engineer');
    expect(screen.getByTestId('status-badge').textContent).not.toBe('Running');
    act(() => source.set(note('', { len: 1 })));
    expect(screen.getByTestId('command-notice').textContent).toBe('Teks prompt tidak disimpan (1 karakter)');
    act(() => source.set(null));
    expect(screen.getByTestId('command-empty').textContent).toContain('Belum ada prompt');
  });
});

describe('CommandPanel motion (design D9)', () => {
  it('Live prompt: types the text in, presses the send button, and lights the orchestrator once', () => {
    const { queue, view } = setup(note('Fix the login bug', { fresh: true }));
    expect(anims.map((a) => a.el.className)).toEqual(expect.arrayContaining(['sw-command__body']));
    const type = anims.find((a) => a.el.classList.contains('sw-command__body'))!;
    expect(type.options.duration).toBeLessThanOrEqual(900);
    expect(String(type.options.easing)).toContain('steps(');
    const press = anims.find((a) => a.el.classList.contains('sw-command__send'))!;
    expect(press.options.duration).toBe(160);
    view.unmount();
    expect(queue.size).toBe(0);
  });

  it('pushes the orchestrator light after the typing', async () => {
    const { queue } = setup(note('go', { fresh: true }));
    expect(queue.size).toBe(0);
    await new Promise((r) => setTimeout(r, 120));
    expect(queue.drain().map((h) => [h.kind, h.from, h.to])).toEqual([['prompt', 'main', 'main']]);
  });

  it('Agent joins later: only its own wire and entry animate in, and the panel does not play again', () => {
    const state1 = crew();
    const source = createObservable<PromptNotice | null>(note('go', { fresh: true }));
    const queue = createHandoffQueue();
    const { rerender } = render(<CommandPanel state={state1} source={source} queue={queue} />);
    anims = [];
    rerender(<CommandPanel state={crew(agent('late', { started_at: at(20) }))} source={source} queue={queue} />);
    const classes = anims.map((a) => a.el.className);
    expect(classes).toEqual(expect.arrayContaining(['sw-command__entry', 'sw-command__wire']));
    expect(classes).not.toContain('sw-command__body');
    anims = [];
    rerender(<CommandPanel state={crew(agent('late', { started_at: at(20) }), agent('later', { started_at: at(21) }))} source={source} queue={queue} />);
    expect(anims.filter((a) => a.el.classList.contains('sw-command__entry'))).toHaveLength(1);
  });

  it('History: a prompt that is not fresh shows its final frame and never animates', () => {
    setup(note('Fix', { fresh: false }), crew(agent('a', { started_at: at(1) })));
    expect(anims).toHaveLength(0);
  });

  it('Reduced motion: shows the final frame at once, with its words, and calls no animate', async () => {
    emulateReducedMotion('reduce');
    const { queue } = setup(note('Fix the login bug', { fresh: true }), crew(agent('a', { started_at: at(1) })));
    expect(anims).toHaveLength(0);
    expect(screen.getByTestId('command-text').textContent).toBe('Fix the login bug');
    expect(within(screen.getByTestId('command-entry')).getByTestId('status-badge').textContent).toBe('Running');
    await new Promise((r) => setTimeout(r, 120));
    expect(queue.size).toBe(0);
  });

  it('a prompt shown again after the panel was empty plays again (scrub back before it, then play)', () => {
    const { view, source } = setup(note('go', { fresh: true }));
    const n = anims.length;
    expect(n).toBeGreaterThan(0);
    act(() => source.set(null));
    view.rerender(<CommandPanel state={crew()} source={source} queue={createHandoffQueue()} />);
    act(() => source.set(note('go', { fresh: true })));
    view.rerender(<CommandPanel state={crew()} source={source} queue={createHandoffQueue()} />);
    expect(anims.length).toBeGreaterThan(n);
  });

  it('a prompt rendered twice plays once', () => {
    const { view, source } = setup(note('go', { fresh: true }));
    const n = anims.length;
    expect(n).toBeGreaterThan(0);
    act(() => source.set(note('go', { fresh: true })));
    view.rerender(<CommandPanel state={crew()} source={source} queue={createHandoffQueue()} />);
    expect(anims).toHaveLength(n);
  });
});
