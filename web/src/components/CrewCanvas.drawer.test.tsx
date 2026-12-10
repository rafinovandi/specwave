import { act, render, screen, waitFor } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { replayActive } from '../state/replay';
import { crewZoom } from '../state/view';
import { agent, change, sixWay, stateOf } from '../test/crew';
import { emulateReducedMotion, loadStyles, srcFile, stubNarrowWindow } from '../test/dom';
import { CrewCanvasView } from './CrewCanvas';

// crew-canvas and dashboard-shell: the agent detail drawer (FR-35, FR-80, ADR-080), tasks 2.2 to 2.5 and 3.1.
const cards = () => screen.queryAllByTestId('agent-card');
const card = (agentId: string) => cards().find((c) => c.dataset.agent === agentId)!;
const drawer = () => screen.queryByTestId('agent-detail') as HTMLDialogElement | null;
const viewport = () => screen.getByTestId('crew-viewport') as HTMLElement;
const stage = () => screen.getByTestId('crew-canvas') as HTMLElement;
const spacer = () => screen.queryByTestId('crew-spacer');
const focused = () => (document.activeElement as HTMLElement | null)?.dataset.agent;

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

  it('The open card chosen again: the drawer stays open for it, and a keyboard choice moves focus into the drawer', async () => {
    const user = userEvent.setup();
    render(<CrewCanvasView state={sixWay()} />);
    await user.click(card('a3'));
    await user.click(card('a3'));
    expect(drawer()!.dataset.agent).toBe('a3');
    expect(document.activeElement).toBe(card('a3'));
    await user.keyboard('{Enter}');
    expect(drawer()!.dataset.agent).toBe('a3');
    expect(document.activeElement).toBe(drawer());
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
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

  it('no component writes a style attribute (CSP): the drawer width is a stylesheet value', () => {
    const css = srcFile('components/crew.css');
    expect(css).toMatch(/\.sw-crew__frame \{[^}]*--sw-drawer-width/);
    for (const f of ['CrewCanvas.tsx', 'AgentDetail.tsx', 'useCanvasZoom.ts', 'useNarrow.ts']) {
      expect(srcFile(`components/${f}`), f).not.toMatch(/setAttribute\(\s*'style'|\bstyle=\{|innerHTML/);
    }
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
