import { act, fireEvent, render, screen, waitFor } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { replayActive } from '../state/replay';
import { createSelection, useSelected, type Selection } from '../state/selection';
import { createStore, type Store } from '../state/store';
import type { Request, State } from '../state/types';
import { crewZoom } from '../state/view';
import { agent, change, sixWay, stateOf, workflow } from '../test/crew';
import { emulateReducedMotion, loadStyles, srcFile, stubNarrowWindow } from '../test/dom';
import { ApprovalInbox } from './ApprovalInbox';
import { ChangeSwitcher } from './ChangeSwitcher';
import { ConnectionIndicator } from './ConnectionIndicator';
import { CrewCanvasView } from './CrewCanvas';
import { LanguageSwitcher } from './LanguageSwitcher';
import { ThemeToggle } from './ThemeToggle';

// crew-canvas and dashboard-shell: the agent detail drawer (FR-35, FR-80, ADR-080), tasks 2.2 to 2.5 and 3.1.
/** Two changes with one agent each, and the orchestrator, which every change shows. */
const switcherState = () =>
  stateOf({
    changes: [change('add-auth', { order: 0 }), change('add-billing', { order: 1 })],
    agents: [agent('main'), agent('a1', { type: 'coder', change_id: 'add-auth' }), agent('b1', { type: 'tester', change_id: 'add-billing' })],
  });
const cards = () => screen.queryAllByTestId('agent-card');
const card = (agentId: string) => cards().find((c) => c.dataset.agent === agentId)!;
const drawer = () => screen.queryByTestId('agent-detail') as HTMLDialogElement | null;
const viewport = () => screen.getByTestId('crew-viewport') as HTMLElement;
const stage = () => screen.getByTestId('crew-canvas') as HTMLElement;
const spacer = () => screen.queryByTestId('crew-spacer');
const focused = () => (document.activeElement as HTMLElement | null)?.dataset.agent;
/** A pointer click. happy-dom's synthetic clicks have `detail` 0, which is a keyboard click to the canvas, so a pointer click says 1 (the second of a double click, 2). */
const click = (el: Element, detail = 1) => fireEvent(el, new MouseEvent('click', { detail, bubbles: true, cancelable: true }));
/** What a real pointer press on something that cannot take focus does before the click: the focused element is blurred, and focus falls to the page body. */
const pressOnNothing = () => (document.activeElement as HTMLElement | null)?.blur();

afterEach(() => {
  vi.restoreAllMocks();
  crewZoom.set(1);
  setLang('en');
  replayActive.set(false);
});

/**
 * The browser rule happy-dom does not model (HTML "blocked by a modal dialog"): while a modal dialog is open,
 * everything outside it is inert, so `focus()` on an element outside it does nothing. A dialog that is closed or
 * removed from the document stops blocking. Chromium (Playwright 1.65.1) behaves so: a card focused while a
 * `showModal()` dialog is open keeps focus in the dialog, and removing the dialog then leaves focus on the body.
 */
function emulateModalInert(focusing = false): void {
  const modals = new Set<HTMLDialogElement>();
  const show = HTMLDialogElement.prototype.show;
  const showModal = HTMLDialogElement.prototype.showModal;
  const close = HTMLDialogElement.prototype.close;
  const focus = HTMLElement.prototype.focus;
  // The HTML dialog focusing steps, which happy-dom does not run: `show()` and `showModal()` move focus to the dialog's
  // first focusable control (the close button), else the dialog. Chromium 159 does so; a listener added after the call
  // sees no focusin (gate finding F1, round 1).
  const focusFirst = (d: HTMLDialogElement) => {
    const c = d.querySelector<HTMLElement>('button:not([disabled]), [href], input:not([disabled]), select, textarea:not([disabled]), [tabindex]:not([tabindex="-1"])');
    (c ?? d).focus();
  };
  vi.spyOn(HTMLDialogElement.prototype, 'showModal').mockImplementation(function (this: HTMLDialogElement) {
    showModal.call(this);
    modals.add(this);
    if (focusing) focusFirst(this);
  });
  vi.spyOn(HTMLDialogElement.prototype, 'show').mockImplementation(function (this: HTMLDialogElement) {
    show.call(this);
    if (focusing) focusFirst(this);
  });
  vi.spyOn(HTMLDialogElement.prototype, 'close').mockImplementation(function (this: HTMLDialogElement, value?: string) {
    modals.delete(this);
    close.call(this, value);
  });
  vi.spyOn(HTMLElement.prototype, 'focus').mockImplementation(function (this: HTMLElement, options?: FocusOptions) {
    const inert = [...modals].some((d) => d.isConnected && d.open && !d.contains(this));
    if (!inert) focus.call(this, options);
  });
}

const rect = (left: number, top: number, width: number, height: number) =>
  ({ x: left, y: top, left, top, width, height, right: left + width, bottom: top + height, toJSON: () => ({}) }) as DOMRect;

/** A 1000 by 500 viewport over a 2000 px wide stage, cards 300 px apart; the drawer covers x 580 to 1000. */
function stubLayout(): void {
  const cls = (el: Element, c: string) => el.classList.contains(c);
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockImplementation(function (this: HTMLElement) {
    return cls(this, 'sw-crew__scroll') ? 1000 : 0;
  });
  vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockImplementation(function (this: HTMLElement) {
    return cls(this, 'sw-crew__scroll') ? 500 : 0;
  });
  vi.spyOn(Element.prototype, 'scrollWidth', 'get').mockImplementation(function (this: Element) {
    return cls(this, 'sw-crew__stage') ? 2000 : cls(this, 'sw-crew__scroll') ? 1000 : 0;
  });
  vi.spyOn(Element.prototype, 'scrollHeight', 'get').mockImplementation(function (this: Element) {
    return cls(this, 'sw-crew__stage') ? 1000 : 0;
  });
  vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
    if (cls(this, 'sw-crew__scroll')) return rect(0, 0, 1000, 500);
    if (cls(this, 'sw-detail')) return rect(580, 0, 420, 500);
    if (this.dataset.testid === 'agent-card') return rect(100 + cards().indexOf(this) * 300 - viewport().scrollLeft, 100 - viewport().scrollTop, 240, 100);
    return rect(0, 0, 0, 0);
  });
}

describe('Detail drawer takes no space until opened', () => {
  it('Nothing chosen: no detail region, empty state, dialog, or reserved column, and the canvas is the whole crew region', () => {
    const { container } = render(<CrewCanvasView state={sixWay()} />);
    expect(drawer()).toBeNull();
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.queryByText('No agent selected')).toBeNull();
    expect(container.querySelector('[data-region="detail"]')).toBeNull();
    expect(container.querySelector('.sw-crew')).toBeNull();
    expect(container.querySelectorAll('[data-region]')).toHaveLength(1);
    expect(spacer()).toBeNull();
  });

  it('the drawer is a child of the canvas frame, below the zoom toolbar, so it never covers the toolbar or the command band', async () => {
    render(<CrewCanvasView state={sixWay()} />);
    await userEvent.setup().click(cards()[1]!);
    const frame = viewport().parentElement!;
    expect(frame.className).toBe('sw-crew__frame');
    expect(drawer()!.parentElement).toBe(frame);
    expect(frame.contains(screen.getByTestId('zoom-fit'))).toBe(false);
    expect(frame.contains(screen.getByTestId('command-panel'))).toBe(false);
  });
});

describe('Detail drawer opens and swaps', () => {
  it('Open by pointer: the drawer shows that agent and focus stays on the card', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a2'));
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(screen.getByRole('dialog', { name: 'coder' })).toBe(drawer());
    expect(drawer()!.open).toBe(true);
    expect(document.activeElement).toBe(card('a2'));
  });

  it('Open by keyboard: Enter opens it and focus moves into it', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    card('a1').focus();
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.agent).toBe('a1');
    expect(document.activeElement).toBe(drawer());
  });

  it('The open card chosen again: a pointer click keeps the drawer open for it, focus is on that card, and the zoom level and scroll position are unchanged', async () => {
    stubLayout();
    crewZoom.set(0.9);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a6'));
    expect(drawer()!.dataset.agent).toBe('a6');
    expect(document.activeElement).toBe(card('a6'));
    // Where the user left the canvas: a close that revealed the card would scroll it into the view (it lies beyond it).
    viewport().scrollLeft = 300;
    viewport().scrollTop = 20;
    const dialog = drawer();
    click(card('a6'), 1);
    expect(drawer()).toBe(dialog);
    expect(drawer()!.dataset.agent).toBe('a6');
    expect(document.activeElement).toBe(card('a6'));
    expect(viewport().scrollLeft).toBe(300);
    expect(viewport().scrollTop).toBe(20);
    expect(crewZoom.get()).toBe(0.9);
  });

  it('The open card chosen again by keyboard: Enter keeps the drawer open for it and focus moves into the drawer', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a3'));
    expect(drawer()!.dataset.agent).toBe('a3');
    expect(document.activeElement).toBe(card('a3'));
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.agent).toBe('a3');
    expect(document.activeElement).toBe(drawer());
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    card('a3').focus();
    await user.keyboard(' ');
    expect(drawer()!.dataset.agent).toBe('a3');
    expect(document.activeElement).toBe(drawer());
  });

  it('a keyboard open focuses the dialog without scrolling the page: both paths pass preventScroll (D11)', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    const focus = vi.spyOn(HTMLElement.prototype, 'focus');
    const onDialog = () => focus.mock.calls.filter((_, i) => focus.mock.contexts[i] === drawer());

    // Enter on a closed card: the dialog does not exist yet, so the [selected] effect focuses it once it is mounted.
    card('a1').focus();
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.agent).toBe('a1');
    expect(document.activeElement).toBe(drawer());
    expect(onDialog().length).toBeGreaterThan(0);
    for (const args of onDialog()) expect(args).toEqual([{ preventScroll: true }]);

    // Enter on another card while the dialog exists: open() focuses the existing dialog.
    card('a2').focus();
    focus.mockClear();
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(document.activeElement).toBe(drawer());
    expect(onDialog().length).toBeGreaterThan(0);
    for (const args of onDialog()) expect(args).toEqual([{ preventScroll: true }]);
  });

  it('Double click on a card: the drawer opens for it and stays open', () => {
    render(<CrewCanvasView state={sixWay()} />);
    click(card('a2'), 1);
    expect(drawer()!.dataset.agent).toBe('a2');
    click(card('a2'), 2);
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
  });

  it('Double click on the open card: the drawer stays open, and the dialog element is the same node before and after (no remount)', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a2'));
    const dialog = drawer()!;
    click(card('a2'), 1);
    expect(drawer()).toBe(dialog);
    click(card('a2'), 2);
    expect(drawer()).toBe(dialog);
    expect(dialog.isConnected).toBe(true);
    expect(dialog.dataset.agent).toBe('a2');
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
  });

  it('Unsent note kept on a click of the open card: a click and then a double click leave the drawer open and the text in the box', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a2'));
    const box = screen.getByTestId('steer-text') as HTMLTextAreaElement;
    box.value = 'check the tests';
    click(card('a2'), 1);
    click(card('a2'), 2);
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(screen.getByTestId('steer-text')).toBe(box);
    expect(box.value).toBe('check the tests');
  });

  it('a click with detail 0 (a screen reader activation) on the open card keeps the drawer open', () => {
    render(<CrewCanvasView state={sixWay()} />);
    click(card('a2'));
    click(card('a2'), 0);
    expect(drawer()!.dataset.agent).toBe('a2');
  });

  it('the open run sub-card chosen again keeps the drawer open like the open card (clicks 1, 2, and 0, same dialog node), and a card of another run moves it', () => {
    const s = stateOf({
      agents: [agent('main'), agent('b1', { type: 'backend', group: 'b1' }), agent('b2', { type: 'backend', group: 'b1' })],
      groups: [{ id: 'b1', parent_id: 'main', type: 'backend', change_id: '', agents: ['b1', 'b2'], runs: 2, latest: 'b2' }],
    });
    render(<CrewCanvasView state={s} />);
    const runs = () => screen.getAllByTestId('run-card');
    expect(runs()).toHaveLength(2);
    click(runs()[0]!);
    expect(drawer()!.dataset.agent).toBe('b1');
    click(runs()[1]!);
    expect(drawer()!.dataset.agent).toBe('b2');
    const dialog = drawer();
    for (const detail of [1, 2, 0]) {
      click(runs()[1]!, detail);
      expect(drawer()).toBe(dialog);
      expect(drawer()!.dataset.agent).toBe('b2');
    }
  });

  it('a workflow run card still shows and hides its members, opens no drawer, and keeps an open drawer open', () => {
    const s = stateOf({
      agents: [agent('main'), agent('w1', { type: 'workflow-subagent', parent_source: 'unknown', workflow_run: 'wf_1', workflow_link: 'explicit' })],
      workflows: [workflow('wf_1', ['w1'], { name: 'review-changes' })],
    });
    render(<CrewCanvasView state={s} />);
    const run = screen.getByTestId('workflow-card');
    expect(cards().map((c) => c.dataset.agent)).toContain('w1');
    click(run);
    expect(drawer()).toBeNull();
    expect(cards().map((c) => c.dataset.agent)).not.toContain('w1');
    click(run);
    expect(cards().map((c) => c.dataset.agent)).toContain('w1');
    click(card('main'));
    expect(drawer()!.dataset.agent).toBe('main');
    click(run);
    expect(drawer()!.dataset.agent).toBe('main');
  });

  it('Another card chosen while open: the same dialog element shows the other agent, and no second drawer appears', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a1'));
    const first = drawer();
    await user.click(card('a4'));
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    expect(drawer()).toBe(first);
    expect(drawer()!.dataset.agent).toBe('a4');
    expect(drawer()!.querySelector('h3')!.textContent).toBe('reviewer');
  });

  it('Canvas usable behind the drawer: arrow keys move focus card to card and the drawer keeps its agent', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a1'));
    await user.keyboard('{ArrowDown}');
    expect(focused()).toBe('a2');
    await user.keyboard('{End}');
    expect(focused()).toBe('a6');
    expect(drawer()!.dataset.agent).toBe('a1');
  });

  it('the zoom keys keep working on the canvas, and are not taken from the drawer\'s own controls', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a1'));
    card('a1').focus();
    await user.keyboard('+');
    expect(crewZoom.get()).toBeGreaterThan(1);
    crewZoom.set(1);
    screen.getByRole('button', { name: 'Close agent details' }).focus();
    await user.keyboard('+');
    expect(crewZoom.get()).toBe(1);
  });

  it('Language switch: the drawer stays open for the same agent with its labels in Bahasa Indonesia', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a2'));
    const d = drawer();
    act(() => setLang('id'));
    expect(drawer()).toBe(d);
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(screen.getByRole('button', { name: id['detail.close'] })).toBeTruthy();
    expect(drawer()!.querySelector('.sw-detail__eyebrow')!.textContent).toBe(id['detail.title']);
  });

  it('Reload: which agent is open lives in memory only, not in the address or browser storage', async () => {
    const user = userEvent.setup();
    const hash = window.location.hash;
    const before = JSON.stringify([window.localStorage, window.sessionStorage]);
    const { unmount } = render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a2'));
    expect(window.location.hash).toBe(hash);
    expect(JSON.stringify([window.localStorage, window.sessionStorage])).toBe(before);
    expect(window.localStorage.length + window.sessionStorage.length).toBe(0);
    unmount();
    render(<CrewCanvasView state={sixWay()} />);
    expect(drawer()).toBeNull();
  });

  // crew-canvas › Detail drawer state kept in memory only › Replay, demo, and export (FR-35, FR-72, FR-73, FR-70):
  // `specwave replay`, `specwave demo` (the replay path), and the export page all set the replay flag.
  it('Replay, demo, and export: the same drawer opens, with the note box and Pause as unavailable as before', async () => {
    replayActive.set(true);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a2'));
    expect(screen.getByRole('dialog', { name: 'coder' })).toBe(drawer());
    expect(drawer()!.open).toBe(true);
    expect((screen.getByTestId('steer-text') as HTMLTextAreaElement).disabled).toBe(true);
    expect((screen.getByTestId('steer-pause') as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByTestId('steer-disabled').textContent).toBe(en['steer.replay']);
  });
});

describe('Detail drawer closes and returns focus', () => {
  it('Close button: the drawer is removed and focus is on the card that opened it', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a2'));
    await user.click(screen.getByRole('button', { name: 'Close agent details' }));
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(card('a2'));
  });

  it('Escape inside the drawer closes it and returns focus to the card', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    card('a5').focus();
    await user.keyboard('{Enter}');
    expect(document.activeElement).toBe(drawer());
    await user.keyboard('{Escape}');
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(card('a5'));
  });

  it('Escape from a card: the drawer closes and focus stays on that card', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a2'));
    card('a4').focus();
    await user.keyboard('{Escape}');
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(card('a4'));
  });

  it('Chosen agent disappears while focus is in the drawer: the drawer closes and focus is on a card, not the page body', async () => {
    const user = userEvent.setup();
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    card('a3').focus();
    await user.keyboard('{Enter}');
    expect(document.activeElement).toBe(drawer());
    const rest = Object.assign(Object.create(null), s.agents);
    delete rest.a3;
    rerender(<CrewCanvasView state={{ ...s, agents: rest }} />);
    await waitFor(() => expect(drawer()).toBeNull());
    await waitFor(() => expect(document.activeElement).not.toBe(document.body));
    expect(document.activeElement?.getAttribute('role')).toBe('treeitem');
    expect((document.activeElement as HTMLElement).tabIndex).toBe(0);
  });

  // crew-canvas › Detail drawer closes and returns focus › Chosen agent disappears (FR-35, FR-84). In a browser Preact
  // runs passive effects after the next frame, while a re-render happens at once. A canvas re-render shortly before
  // Enter (here a roving-focus move made outside act, as an arrow key or a live update is in a browser) leaves the
  // canvas's effects queued ahead of the new drawer's, so the canvas moves focus into the drawer before the drawer's
  // own effects run. The drawer must still count as holding focus, so its agent leaving gives focus to the canvas.
  it('Chosen agent disappears after a keyboard open that came within one frame of a canvas re-render: focus is on a card, not the page body', async () => {
    const user = userEvent.setup({ delay: null });
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    await act(async () => {
      await new Promise((r) => setTimeout(r, 80)); // the mount's effects have run
    });
    card('a3').focus(); // the canvas re-renders; its effects wait for the next frame
    await Promise.resolve();
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.agent).toBe('a3');
    expect(document.activeElement).toBe(drawer());
    const rest = Object.assign(Object.create(null), s.agents);
    delete rest.a3;
    rerender(<CrewCanvasView state={{ ...s, agents: rest }} />);
    await waitFor(() => expect(drawer()).toBeNull());
    await waitFor(() => expect(document.activeElement).not.toBe(document.body));
    expect(document.activeElement?.getAttribute('role')).toBe('treeitem');
    expect((document.activeElement as HTMLElement).tabIndex).toBe(0);
  });

  // The scenario names no starting place for focus: once the chosen card and its drawer are gone and focus has fallen to the
  // page body, the canvas's tab stop takes it (FR-35, FR-84). Gate finding F1 (round 1), cases A and B.
  it('A: narrow sheet opened by tap, the sheet holds focus, the agent leaves: focus is on a card, not the page body', async () => {
    emulateModalInert(true);
    stubNarrowWindow(true);
    const user = userEvent.setup();
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    await user.click(card('a3'));
    expect(drawer()!.dataset.mode).toBe('sheet');
    expect(drawer()!.contains(document.activeElement)).toBe(true);
    const rest = Object.assign(Object.create(null), s.agents);
    delete rest.a3;
    rerender(<CrewCanvasView state={{ ...s, agents: rest }} />);
    await waitFor(() => expect(drawer()).toBeNull());
    await waitFor(() => expect(document.activeElement).not.toBe(document.body));
    expect(document.activeElement?.getAttribute('role')).toBe('treeitem');
    expect((document.activeElement as HTMLElement).tabIndex).toBe(0);
  });

  it('B: wide drawer opened by click, focus stays on the chosen card, the card is removed with its agent: focus is on a card, not the page body', async () => {
    emulateModalInert(true);
    const user = userEvent.setup();
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    await user.click(card('a3'));
    expect(document.activeElement).toBe(card('a3'));
    const rest = Object.assign(Object.create(null), s.agents);
    delete rest.a3;
    rerender(<CrewCanvasView state={{ ...s, agents: rest }} />);
    await waitFor(() => expect(drawer()).toBeNull());
    await waitFor(() => expect(document.activeElement).not.toBe(document.body));
    expect(document.activeElement?.getAttribute('role')).toBe('treeitem');
    expect((document.activeElement as HTMLElement).tabIndex).toBe(0);
  });

  it('Chosen agent disappears while focus is elsewhere: the drawer closes and focus is not taken', async () => {
    const user = userEvent.setup();
    const s = sixWay();
    const { rerender } = render(<CrewCanvasView state={s} />);
    await user.click(card('a3'));
    const other = document.createElement('button');
    document.body.appendChild(other);
    other.focus();
    const rest = Object.assign(Object.create(null), s.agents);
    delete rest.a3;
    rerender(<CrewCanvasView state={{ ...s, agents: rest }} />);
    await waitFor(() => expect(drawer()).toBeNull());
    expect(document.activeElement).toBe(other);
    other.remove();
  });
});

describe('Detail drawer never hides the focused card', () => {
  it('While open and wide, a trailing spacer extends the scroll range; it is out of the stage, hidden from assistive technology, and gone when closed', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    expect(spacer()).toBeNull();
    await user.click(card('a1'));
    const sp = spacer()!;
    expect(sp).not.toBeNull();
    expect(sp.getAttribute('aria-hidden')).toBe('true');
    expect(sp.tabIndex).toBe(-1);
    expect(stage().contains(sp)).toBe(false);
    expect(viewport().contains(sp)).toBe(true);
    await user.click(screen.getByRole('button', { name: 'Close agent details' }));
    expect(spacer()).toBeNull();
  });

  it('the spacer takes no layout: out of flow, as wide as the content plus the drawer, and nothing painted', () => {
    const css = srcFile('components/crew.css');
    const rule = css.slice(css.indexOf('.sw-crew__spacer {'), css.indexOf('}', css.indexOf('.sw-crew__spacer {')));
    expect(rule).toMatch(/position:\s*absolute/);
    expect(rule).toMatch(/width:\s*calc\(100%\s*\+\s*var\(--sw-drawer-width\)\)/);
    expect(rule).toMatch(/visibility:\s*hidden/);
    expect(css).toMatch(/--sw-drawer-width:\s*min\(420px,\s*80cqw\)/);
  });

  it('Card under the drawer edge: End brings the last card out from under the drawer, beside it', async () => {
    stubLayout();
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a1'));
    card('a1').focus();
    await user.keyboard('{End}');
    expect(focused()).toBe('a6');
    const r = card('a6').getBoundingClientRect();
    expect(r.right).toBeLessThanOrEqual(drawer()!.getBoundingClientRect().left);
    expect(r.left).toBeGreaterThanOrEqual(0);
    expect(viewport().scrollLeft).toBe(1568);
  });

  it('Arrow move to a card the drawer would hide scrolls it into the free part; without the drawer the same move needs no scroll', async () => {
    stubLayout();
    const user = userEvent.setup();
    const { unmount } = render(<CrewCanvasView state={sixWay()} />);
    card('a1').focus();
    await user.keyboard('{ArrowDown}');
    expect(focused()).toBe('a2');
    // Card a2 sits at x 700 to 940: inside the 1000 px view, so alone it needs no scroll.
    expect(viewport().scrollLeft).toBe(0);
    unmount();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a1'));
    card('a1').focus();
    await user.keyboard('{ArrowDown}');
    expect(focused()).toBe('a2');
    expect(card('a2').getBoundingClientRect().right).toBeLessThanOrEqual(drawer()!.getBoundingClientRect().left);
    expect(viewport().scrollLeft).toBe(940 + 8 - 580);
  });

  it('Opening does not reflow: opening and closing leave the scroll position, zoom level, stage width, and card positions as they were', async () => {
    stubLayout();
    crewZoom.set(0.9);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    viewport().scrollLeft = 300;
    viewport().scrollTop = 20;
    const snap = () => ({
      left: viewport().scrollLeft,
      top: viewport().scrollTop,
      zoom: crewZoom.get(),
      stageWidth: stage().style.width,
      stageVar: stage().style.getPropertyValue('--sw-zoom'),
      sizer: (viewport().querySelector('.sw-crew__sizer') as HTMLElement).style.cssText,
      pos: cards().map((c) => c.getBoundingClientRect().left),
    });
    const before = snap();
    await user.click(card('a2'));
    expect(snap()).toEqual(before);
    await user.click(screen.getByRole('button', { name: 'Close agent details' }));
    expect(drawer()).toBeNull();
    expect(snap()).toEqual(before);
  });

  it('Opening does not scroll the page: the frame clips the sliding drawer horizontally with overflow-x: clip, never hidden, so the page gains no scroll range', () => {
    const css = srcFile('components/crew.css');
    const rule = css.slice(css.indexOf('.sw-crew__frame {'), css.indexOf('}', css.indexOf('.sw-crew__frame {')));
    expect(rule).toMatch(/overflow-x:\s*clip\s*;/);
    expect(rule).not.toMatch(/overflow(-x)?:\s*hidden/);
    expect(rule).not.toMatch(/overflow(-y)?:\s*(auto|scroll|hidden)/);
    expect(rule).not.toMatch(/(^|[^-])overflow:/);
    // The slide itself is unchanged.
    expect(css).toMatch(/animation-duration:\s*160ms/);
  });

  it('no component writes a style attribute (CSP): the drawer width is a stylesheet value', () => {
    const css = srcFile('components/crew.css');
    expect(css).toMatch(/\.sw-crew__frame \{[^}]*--sw-drawer-width/);
    for (const f of ['CrewCanvas.tsx', 'AgentDetail.tsx', 'useCanvasZoom.ts', 'useNarrow.ts']) {
      expect(srcFile(`components/${f}`), f).not.toMatch(/setAttribute\(\s*'style'|\bstyle=\{|innerHTML/);
    }
  });
});

describe('Detail drawer closes on a click outside', () => {
  /** The wide window with the page around the canvas: a heading, a button with an action, selectable text, and the three display controls. */
  function page(onAction = () => {}, onLink = () => {}, onRow = () => {}) {
    return render(
      <>
        <LanguageSwitcher />
        <ThemeToggle />
        <section data-testid="region-bg">
          <h2 tabIndex={-1} data-testid="stream-heading">
            Message stream
          </h2>
          <ul>
            <li tabIndex={0} data-sw-action data-testid="stream-row" onClick={onRow}>
              Planner briefed the coder
            </li>
          </ul>
        </section>
        <p data-testid="stream-text">Planner briefed the coder about the tests.</p>
        <a
          href="#elsewhere"
          data-testid="outside-link"
          onClick={(e) => {
            e.preventDefault();
            onLink();
          }}
        >
          Outside link
        </a>
        <button type="button" data-testid="outside-btn" onClick={onAction}>
          Outside action
        </button>
        <CrewCanvasView state={sixWay()} />
      </>,
    );
  }
  const heading = () => screen.getByTestId('stream-heading');
  const outsideBtn = () => screen.getByTestId('outside-btn');
  const outsideLink = () => screen.getByTestId('outside-link');
  const streamRow = () => screen.getByTestId('stream-row');
  const note = () => screen.getByTestId('steer-text') as HTMLTextAreaElement;

  it('Click on empty canvas: the drawer is removed, focus is on the card that opened it, and the zoom level and scroll position are unchanged', async () => {
    stubLayout();
    crewZoom.set(0.9);
    const user = userEvent.setup();
    page();
    await user.click(card('a6'));
    expect(drawer()).not.toBeNull();
    viewport().scrollLeft = 300;
    viewport().scrollTop = 20;
    pressOnNothing();
    expect(document.activeElement).toBe(document.body);
    click(stage());
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(card('a6'));
    // The canvas did not scroll the card clear of the drawer, or anywhere else.
    expect(viewport().scrollLeft).toBe(300);
    expect(viewport().scrollTop).toBe(20);
    expect(crewZoom.get()).toBe(0.9);
  });

  it('Click elsewhere on the page: the message stream heading closes the drawer', async () => {
    const user = userEvent.setup();
    page();
    await user.click(card('a2'));
    await user.click(heading());
    expect(drawer()).toBeNull();
  });

  it('Click on a control outside the drawer: a button, a link, and a message row each keep the drawer open, their own action runs, and focus the click placed on them stays there', async () => {
    const action = vi.fn();
    const link = vi.fn();
    const row = vi.fn();
    const user = userEvent.setup();
    page(action, link, row);
    await user.click(card('a2'));
    await user.click(outsideBtn());
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(action).toHaveBeenCalledTimes(1);
    expect(document.activeElement).toBe(outsideBtn());
    await user.click(outsideLink());
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(link).toHaveBeenCalledTimes(1);
    await user.click(streamRow());
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(row).toHaveBeenCalledTimes(1);
    expect(document.activeElement).toBe(streamRow());
  });

  it('Click on a control outside the drawer, with focus in the drawer and the click not moving it (Safari): the drawer stays open, the action runs, and focus stays in the drawer', async () => {
    const action = vi.fn();
    const link = vi.fn();
    const row = vi.fn();
    const user = userEvent.setup();
    page(action, link, row);
    card('a2').focus();
    await user.keyboard('{Enter}');
    expect(document.activeElement).toBe(drawer());
    click(outsideBtn());
    click(outsideLink());
    click(streamRow());
    expect(drawer()!.dataset.agent).toBe('a2');
    expect([action, link, row].map((f) => f.mock.calls.length)).toEqual([1, 1, 1]);
    expect(document.activeElement).toBe(drawer());
  });

  it('every action kind keeps the drawer open: native controls, widget roles, and a data-sw-action element; an element with only a tabindex, or none of them, closes it', async () => {
    const user = userEvent.setup();
    page();
    const host = screen.getByTestId('region-bg');
    const make = (html: Record<string, string>) =>
      Object.entries(html).map(([name, attrs]) => {
        const el = document.createElement(name.split('#')[0]!);
        for (const [k, v] of attrs === '' ? [] : attrs.split(';').map((p) => p.split('=') as [string, string])) el.setAttribute(k, v);
        host.appendChild(el);
        return el;
      });
    const actions = make({
      'a#1': 'href=#x',
      'button#1': '',
      'input#1': '',
      'select#1': '',
      'textarea#1': '',
      'summary#1': '',
      'label#1': '',
      'div#1': 'role=button',
      'div#2': 'role=link',
      'div#3': 'role=tab',
      'div#4': 'role=option',
      'div#5': 'role=menuitem',
      'div#6': 'role=checkbox',
      'div#7': 'role=radio',
      'div#8': 'role=switch',
      'div#9': 'data-sw-action=',
      'span#1': 'data-sw-action=',
    });
    for (const el of actions) {
      if (drawer() === null) await user.click(card('a2'));
      expect(drawer()).not.toBeNull();
      click(el);
      expect(drawer(), el.outerHTML).not.toBeNull();
    }
    // An anchor with no href, a plain div, a heading, and a plain element that only takes focus (tabindex 0 or -1) are empty space.
    const empties = make({ 'a#2': '', 'div#10': '', 'h3#1': 'tabindex=-1', 'h1#1': 'tabindex=0', 'div#11': 'tabindex=0', 'span#2': 'tabindex=-1' });
    for (const el of empties) {
      click(el);
      expect(drawer(), el.outerHTML).toBeNull();
      await user.click(card('a2'));
    }
  });

  it('a click on the background of a region (a section with no action in the click path) closes the drawer', async () => {
    const user = userEvent.setup();
    page();
    await user.click(card('a2'));
    click(screen.getByTestId('region-bg'));
    expect(drawer()).toBeNull();
  });

  it('a heading that cannot be focused by a click, with focus in the drawer: the drawer is removed and focus is on the card; one the click focused keeps focus', async () => {
    const user = userEvent.setup();
    page();
    card('a4').focus();
    await user.keyboard('{Enter}');
    click(heading());
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(card('a4'));
    // A browser focuses a tabindex="-1" heading that is clicked, and that placed focus stays (the card is not taken back).
    await user.click(card('a4'));
    heading().focus();
    click(heading());
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(heading());
  });

  it('Click on another card: the drawer stays open and shows the other agent', async () => {
    const user = userEvent.setup();
    page();
    await user.click(card('a1'));
    await user.click(card('a4'));
    expect(drawer()!.dataset.agent).toBe('a4');
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
  });

  it('Pan does not close: a press that moves more than 4 px, released, and the click that ends it, leave the drawer open for the same agent', async () => {
    stubLayout();
    const user = userEvent.setup();
    page();
    await user.click(card('a1'));
    const ptr = (type: string, x: number, y: number) =>
      fireEvent(stage(), new PointerEvent(type, { bubbles: true, cancelable: true, pointerId: 1, pointerType: 'mouse', clientX: x, clientY: y, button: 0 }));
    ptr('pointerdown', 300, 300);
    ptr('pointermove', 260, 300);
    expect(viewport().scrollLeft).toBe(40);
    ptr('pointerup', 260, 300);
    click(stage());
    expect(drawer()!.dataset.agent).toBe('a1');
    // The next click is an ordinary one again.
    click(stage());
    expect(drawer()).toBeNull();
  });

  it('Zoom and language controls keep it open: Zoom in, the "ID" option, and the theme toggle leave the drawer open for the same agent, in Bahasa Indonesia', async () => {
    const user = userEvent.setup();
    page();
    await user.click(card('a2'));
    await user.click(screen.getByTestId('zoom-in'));
    expect(crewZoom.get()).toBeGreaterThan(1);
    expect(drawer()!.dataset.agent).toBe('a2');
    await user.click(screen.getByRole('button', { name: /^ID:/ }));
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(drawer()!.querySelector('.sw-detail__eyebrow')!.textContent).toBe(id['detail.title']);
    await user.click(document.querySelector('.sw-theme')!);
    expect(drawer()!.dataset.agent).toBe('a2');
    await user.click(screen.getByTestId('zoom-fit'));
    expect(drawer()!.dataset.agent).toBe('a2');
  });

  it('the zoom group, the language group, and the theme toggle carry no marker: the general action rule keeps the drawer open for them', () => {
    const { container } = page();
    expect(container.querySelectorAll('[data-keeps-drawer]')).toHaveLength(0);
    expect(screen.getByTestId('crew-zoom').hasAttribute('data-keeps-drawer')).toBe(false);
    expect(document.querySelector('.sw-lang')!.hasAttribute('data-keeps-drawer')).toBe(false);
    expect(document.querySelector('.sw-theme')!.hasAttribute('data-keeps-drawer')).toBe(false);
  });

  describe('with the change switcher', () => {
    const store = (): Store => createStore({ initial: switcherState(), schedule: (cb) => cb() });
    function Dashboard({ store: st, source }: { store: Store; source: Selection }) {
      const { state, id } = useSelected(st, source);
      return (
        <>
          <ChangeSwitcher store={st} source={source} />
          <CrewCanvasView state={state} changeId={id} />
        </>
      );
    }
    const option = (changeId: string) => screen.getAllByTestId('change-option').find((o) => o.dataset.change === changeId)!;

    it('Click on a change in the switcher: the drawer stays open for an agent still shown, and closes when the agent leaves the canvas', async () => {
      const user = userEvent.setup();
      const source = createSelection();
      render(<Dashboard store={store()} source={source} />);
      await user.click(option('add-auth'));
      expect(card('a1')).toBeDefined();
      // The orchestrator is shown for every change: the drawer stays open, and the click chose the change.
      await user.click(card('main'));
      expect(drawer()!.dataset.agent).toBe('main');
      await user.click(option('add-billing'));
      expect(source.pinned.get()).toBe('add-billing');
      expect(drawer()!.dataset.agent).toBe('main');
      expect(card('a1')).toBeUndefined();
      // An agent of the shown change stays open when the shown change is chosen again, and leaves with its change.
      await user.click(card('b1'));
      expect(drawer()!.dataset.agent).toBe('b1');
      await user.click(option('add-billing'));
      expect(drawer()!.dataset.agent).toBe('b1');
      await user.click(option('add-auth'));
      expect(source.pinned.get()).toBe('add-auth');
      await waitFor(() => expect(drawer()).toBeNull());
      expect(card('b1')).toBeUndefined();
    });

    it('Focus targets are not actions: a click on the listbox outside any option closes the drawer, a click on an option keeps it open', async () => {
      const user = userEvent.setup();
      const source = createSelection();
      render(<Dashboard store={store()} source={source} />);
      await user.click(card('main'));
      expect(drawer()!.dataset.agent).toBe('main');
      const list = screen.getByRole('listbox');
      expect(list.getAttribute('tabindex')).toBe('0');
      click(list);
      expect(drawer()).toBeNull();
      await user.click(card('main'));
      click(option('add-auth'));
      expect(drawer()!.dataset.agent).toBe('main');
      expect(source.pinned.get()).toBe('add-auth');
    });
  });

  describe('Focus targets are not actions', () => {
    const T = '2026-11-30T10:00:00.000Z';
    const req = (id: string, status: 'pending' | 'resolved'): Request => ({
      id,
      agent_id: 'a1',
      change_id: 'add-auth',
      tool: 'Bash',
      command: 'ls -la',
      summary: '',
      status,
      outcome: status === 'resolved' ? 'allow' : '',
      by: status === 'resolved' ? 'user' : '',
      requested_at: T,
      decided_at: status === 'resolved' ? T : null,
    });
    function inboxPage() {
      const st = sixWay();
      st.requests = { r1: req('r1', 'pending'), r2: req('r2', 'resolved') } as State['requests'];
      const store = createStore({ initial: st, schedule: (cb) => cb() });
      return render(
        <>
          <ConnectionIndicator />
          <ApprovalInbox store={store} decide={async () => ({ kind: 'ok' as const })} now={Date.parse(T) + 1000} />
          <CrewCanvasView state={st} />
        </>,
      );
    }
    const open = async (user: ReturnType<typeof userEvent.setup>) => {
      if (drawer() === null) await user.click(card('a2'));
      expect(drawer()).not.toBeNull();
    };

    it('a click on the body of a pending approval card closes the drawer; a click on its own button keeps it open', async () => {
      const user = userEvent.setup();
      const decide = vi.fn(async () => ({ kind: 'ok' as const }));
      const st = sixWay();
      st.requests = { r1: req('r1', 'pending') } as State['requests'];
      render(
        <>
          <ApprovalInbox store={createStore({ initial: st, schedule: (cb) => cb() })} decide={decide} now={Date.parse(T) + 1000} />
          <CrewCanvasView state={st} />
        </>,
      );
      const article = screen.getByTestId('approval-card').querySelector('article')!;
      expect(article.getAttribute('tabindex')).toBe('-1');
      await open(user);
      click(article);
      expect(drawer()).toBeNull();
      await open(user);
      click(screen.getByTestId('approval-command'));
      expect(drawer()).toBeNull();
      await open(user);
      click(screen.getByRole('button', { name: /^Approve/ }));
      expect(drawer()!.dataset.agent).toBe('a2');
      expect(decide).toHaveBeenCalledTimes(1);
    });

    it('a click on the body of a resolved approval card (tabindex -1 set after it resolves) closes the drawer', async () => {
      const user = userEvent.setup();
      inboxPage();
      await user.click(screen.getByTestId('decided-toggle'));
      const item = screen.getAllByTestId('decided-item').find((li) => li.dataset.requestId === 'r2')!;
      // The inbox sets tabindex="-1" on the card it moves focus to once one resolves.
      item.setAttribute('tabindex', '-1');
      await open(user);
      click(item);
      expect(drawer()).toBeNull();
      await open(user);
      click(item.querySelector('.sw-decided__tool')!);
      expect(drawer()).toBeNull();
    });

    it('a click on the connection indicator (role status, tabindex 0) closes the drawer', async () => {
      const user = userEvent.setup();
      inboxPage();
      const indicator = screen.getByTestId('connection-indicator');
      expect(indicator.getAttribute('role')).toBe('status');
      expect(indicator.getAttribute('tabindex')).toBe('0');
      await open(user);
      click(indicator);
      expect(drawer()).toBeNull();
    });

    it('a message row (data-sw-action, no widget role) still keeps the drawer open and runs its own click', async () => {
      const user = userEvent.setup();
      const row = vi.fn();
      render(
        <>
          <ul>
            <li tabIndex={0} data-sw-action data-testid="row" onClick={row}>
              Planner briefed the coder
            </li>
          </ul>
          <CrewCanvasView state={sixWay()} />
        </>,
      );
      await open(user);
      click(screen.getByTestId('row'));
      expect(drawer()!.dataset.agent).toBe('a2');
      expect(row).toHaveBeenCalledTimes(1);
    });

    it('a region heading with tabindex -1 still closes the drawer', async () => {
      const user = userEvent.setup();
      render(
        <>
          <h2 tabIndex={-1} data-testid="region-heading">
            Message stream
          </h2>
          <CrewCanvasView state={sixWay()} />
        </>,
      );
      await open(user);
      click(screen.getByTestId('region-heading'));
      expect(drawer()).toBeNull();
    });
  });

  it('Selecting text does not close: a click that ends a selection leaves the drawer open, and the next plain click closes it', async () => {
    const user = userEvent.setup();
    page();
    await user.click(card('a2'));
    const text = screen.getByTestId('stream-text');
    const range = document.createRange();
    range.selectNodeContents(text);
    const sel = window.getSelection()!;
    sel.removeAllRanges();
    sel.addRange(range);
    expect(sel.isCollapsed).toBe(false);
    click(text);
    expect(drawer()!.dataset.agent).toBe('a2');
    sel.removeAllRanges();
    click(text);
    expect(drawer()).toBeNull();
  });

  it('Unsent note kept: with text in the note box the drawer stays open and the box keeps its text; with the box empty it closes', async () => {
    const user = userEvent.setup();
    page();
    await user.click(card('a2'));
    note().value = 'check the tests';
    click(stage());
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(note().value).toBe('check the tests');
    note().value = '';
    click(stage());
    expect(drawer()).toBeNull();
  });

  it('Keyboard activation outside: a click with detail 0, and Enter on a focused button outside, leave the drawer open while the button\'s action runs', async () => {
    const action = vi.fn();
    const user = userEvent.setup();
    page(action);
    await user.click(card('a2'));
    click(stage(), 0);
    expect(drawer()!.dataset.agent).toBe('a2');
    outsideBtn().focus();
    await user.keyboard('{Enter}');
    expect(action).toHaveBeenCalledTimes(1);
    expect(drawer()!.dataset.agent).toBe('a2');
  });

  it('a click on something inside the drawer never closes it', async () => {
    const user = userEvent.setup();
    page();
    await user.click(card('a2'));
    click(drawer()!.querySelector('h3')!);
    click(drawer()!);
    expect(drawer()!.dataset.agent).toBe('a2');
  });

  it('Narrow sheet unchanged: a click on the page behind the sheet does not close it, and no listener is added', async () => {
    stubNarrowWindow(true);
    const add = vi.spyOn(document, 'addEventListener');
    const user = userEvent.setup();
    page();
    card('a2').focus();
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.mode).toBe('sheet');
    click(stage());
    click(heading());
    expect(drawer()!.dataset.agent).toBe('a2');
    expect(add.mock.calls.filter(([type]) => type === 'click')).toHaveLength(0);
    await user.click(screen.getByRole('button', { name: 'Close agent details' }));
    expect(drawer()).toBeNull();
  });

  it('the listener lives only while the wide drawer is open: added on open, removed on close, on a mode change to the sheet, and on unmount', async () => {
    const setNarrow = stubNarrowWindow(false);
    const add = vi.spyOn(document, 'addEventListener');
    const remove = vi.spyOn(document, 'removeEventListener');
    const clicks = (spy: typeof add) => spy.mock.calls.filter(([type]) => type === 'click');
    const user = userEvent.setup();
    const { unmount } = page();
    expect(clicks(add)).toHaveLength(0);
    await user.click(card('a2'));
    await waitFor(() => expect(clicks(add)).toHaveLength(1));
    const fn = clicks(add)[0]![1];
    click(stage());
    expect(drawer()).toBeNull();
    await waitFor(() => expect(clicks(remove).map(([, f]) => f)).toContain(fn));
    // After close a later click does nothing: the drawer is already gone and nothing is listening.
    const live = clicks(add).length - clicks(remove).length;
    expect(live).toBe(0);
    // Open again, narrow the window (the sheet needs no listener), widen it, and unmount.
    await user.click(card('a3'));
    await waitFor(() => expect(clicks(add)).toHaveLength(2));
    setNarrow(true);
    await waitFor(() => expect(clicks(add).length - clicks(remove).length).toBe(0));
    setNarrow(false);
    await waitFor(() => expect(clicks(add).length - clicks(remove).length).toBe(1));
    unmount();
    expect(clicks(add).length - clicks(remove).length).toBe(0);
  });

  it('Closing is instant: the drawer is gone as soon as the click is handled, with motion allowed or reduced', async () => {
    for (const motion of ['no-preference', 'reduce'] as const) {
      emulateReducedMotion(motion);
      const user = userEvent.setup();
      const { unmount } = page();
      await user.click(card('a2'));
      click(stage());
      expect(drawer()).toBeNull();
      unmount();
    }
    emulateReducedMotion('no-preference');
  });

  it('Replay, demo, and export: the drawer closes in the same way when the page is a recording', async () => {
    replayActive.set(true);
    const user = userEvent.setup();
    page();
    await user.click(card('a2'));
    click(stage());
    expect(drawer()).toBeNull();
  });

  it('the Escape, close button, and cancel paths still return focus to the card and scroll it into view', async () => {
    stubLayout();
    const user = userEvent.setup();
    page();
    await user.click(card('a6'));
    await user.click(screen.getByRole('button', { name: 'Close agent details' }));
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(card('a6'));
    // The reveal runs for these paths: the last card, far right, is brought into the view.
    expect(viewport().scrollLeft).toBeGreaterThan(0);
  });
});

describe('Detail drawer on a narrow screen', () => {
  it('Sheet at 400 px: a modal dialog with no spacer, a close button, and Escape (cancel) closing it with focus back on the card', async () => {
    const showModal = vi.spyOn(HTMLDialogElement.prototype, 'showModal');
    const show = vi.spyOn(HTMLDialogElement.prototype, 'show');
    stubNarrowWindow(true);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    card('a2').focus();
    await user.keyboard('{Enter}');
    expect(showModal).toHaveBeenCalledTimes(1);
    expect(show).not.toHaveBeenCalled();
    expect(drawer()!.dataset.mode).toBe('sheet');
    expect(spacer()).toBeNull();
    expect(screen.getByRole('button', { name: 'Close agent details' })).toBeTruthy();
    act(() => {
      drawer()!.dispatchEvent(new Event('cancel', { cancelable: true }));
    });
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(card('a2'));
  });

  it('Window narrows while open: the drawer stays open for the same agent as a sheet, with focus still inside it', async () => {
    const setNarrow = stubNarrowWindow(false);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    card('a3').focus();
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.mode).toBe('drawer');
    expect(spacer()).not.toBeNull();
    const d = drawer();
    setNarrow(true);
    expect(drawer()).toBe(d);
    expect(drawer()!.dataset.agent).toBe('a3');
    expect(drawer()!.dataset.mode).toBe('sheet');
    expect(drawer()!.open).toBe(true);
    expect(drawer()!.contains(document.activeElement)).toBe(true);
    expect(spacer()).toBeNull();
    setNarrow(false);
    expect(drawer()!.dataset.agent).toBe('a3');
    expect(drawer()!.dataset.mode).toBe('drawer');
    expect(drawer()!.contains(document.activeElement)).toBe(true);
    expect(spacer()).not.toBeNull();
  });

  it('the sheet styles: full viewport at 560 px or less, a 44 px close target', () => {
    const css = srcFile('components/crew.css');
    const m = css.match(/@media \(max-width: 560px\) \{\s*\.sw-detail \{([^}]*)\}\s*\.sw-detail__close \{([^}]*)\}/);
    expect(m).not.toBeNull();
    expect(m![1]).toMatch(/position:\s*fixed/);
    expect(m![1]).toMatch(/inset:\s*0/);
    expect(m![1]).toMatch(/width:\s*100%/);
    expect(m![2]).toMatch(/min-width:\s*44px/);
    expect(m![2]).toMatch(/min-height:\s*44px/);
  });
});

// crew-canvas › Detail drawer on a narrow screen (FR-84): "the rest of the page is inert while it is open, and Escape
// or the close button closes it and returns focus to the card". These cases apply the browser's inert rule
// (emulateModalInert), which the plain happy-dom cases above cannot see.
describe('Detail drawer on a narrow screen, with the page behind the sheet inert as in a browser', () => {
  it('the emulated rule holds: a card behind the open sheet cannot take focus', async () => {
    emulateModalInert();
    stubNarrowWindow(true);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    card('a2').focus();
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.mode).toBe('sheet');
    expect(document.activeElement).toBe(drawer());
    card('a4').focus();
    expect(document.activeElement).toBe(drawer());
  });

  it('Sheet at 400 px: the close button closes the sheet and focus is back on the card that opened it, not the page body', async () => {
    emulateModalInert();
    stubNarrowWindow(true);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    card('a2').focus();
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.mode).toBe('sheet');
    await user.click(screen.getByRole('button', { name: 'Close agent details' }));
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(card('a2'));
  });

  it('Sheet at 400 px: Escape closes the sheet and focus is back on the card that opened it, not the page body', async () => {
    emulateModalInert();
    stubNarrowWindow(true);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    card('a5').focus();
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.mode).toBe('sheet');
    await user.keyboard('{Escape}');
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(card('a5'));
  });

  it('Sheet at 400 px: the native cancel (Escape on a modal dialog) closes the sheet and focus is back on the card', async () => {
    emulateModalInert();
    stubNarrowWindow(true);
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    card('a3').focus();
    await user.keyboard('{Enter}');
    act(() => {
      drawer()!.dispatchEvent(new Event('cancel', { cancelable: true }));
    });
    expect(drawer()).toBeNull();
    expect(document.activeElement).toBe(card('a3'));
  });
});

describe('Detail drawer motion (NFR-09)', () => {
  const durations = (el: Element) => {
    const s = getComputedStyle(el);
    return { animation: s.animationDuration, transition: s.transitionDuration };
  };

  it('Motion allowed: the drawer slides in over 160 ms, on transform only', async () => {
    loadStyles();
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a1'));
    expect(durations(drawer()!).animation).toBe('160ms');
    expect(getComputedStyle(drawer()!).animationName).toBe('sw-drawer-in');
    const css = srcFile('components/crew.css');
    const kf = css.slice(css.indexOf('@keyframes sw-drawer-in'), css.indexOf('.sw-detail__eyebrow'));
    expect(kf.replace(/\s+/g, ' ')).toMatch(/^@keyframes sw-drawer-in \{ from \{ transform: translateX\(100%\); \} to \{ transform: translateX\(0\); \} \}/);
  });

  // NFR-09: motion honours prefers-reduced-motion.
  it('Reduced motion: the drawer\'s computed transition and animation durations are zero', async () => {
    emulateReducedMotion('reduce');
    loadStyles();
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a1'));
    expect(drawer()!.open).toBe(true);
    expect(durations(drawer()!).animation).toMatch(/^0s(, 0s)*$/);
    expect(durations(drawer()!).transition).toMatch(/^0s(, 0s)*$/);
  });
});

describe('Roomier crew canvas', () => {
  it('the viewport is at least 24 rem tall and at most 85% of the window height, scrolling inside; the grid column and its breakpoint are gone', () => {
    const crew = srcFile('components/crew.css');
    const rule = crew.slice(crew.indexOf('.sw-crew__scroll {'), crew.indexOf('}', crew.indexOf('.sw-crew__scroll {')));
    expect(rule).toMatch(/min-height:\s*24rem/);
    expect(rule).toMatch(/max-height:\s*85vh/);
    expect(rule).toMatch(/max-height:\s*85dvh/);
    expect(rule).toMatch(/overflow:\s*auto/);
    expect(rule).toMatch(/padding:\s*var\(--space-8\)/);
    expect(rule).not.toMatch(/75vh/);
    const shell = srcFile('components/shell.css');
    expect(shell).not.toMatch(/\.sw-crew\s*\{/);
    expect(shell).not.toMatch(/340px/);
    expect(shell).not.toMatch(/max-width:\s*1100px/);
  });

  it('a small crew gets the 24 rem floor from the stylesheet', () => {
    loadStyles();
    render(<CrewCanvasView state={stateOf({ changes: [change('c')], agents: [agent('main'), agent('x', { change_id: 'c' })] })} />);
    expect(getComputedStyle(viewport()).minHeight).toBe('384px');
  });
});
