import { act, cleanup, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { agent, change, group, message, stateOf } from '../test/crew';
import { loadStyles, srcFile } from '../test/dom';
import { AgentDetail, latestMessages } from './AgentDetail';
import { CloseIcon } from './icons';
import { buildCrew } from './crew-model';

// crew-canvas › Agent detail panel (FR-35), task 4.1.
function detail(state: ReturnType<typeof stateOf>, key: string, onClose = () => {}) {
  const m = buildCrew(state);
  const c = m.cards.get(key)!;
  const parent = c.parent === null ? null : (m.cards.get(c.parent) ?? null);
  return render(<AgentDetail card={c} state={state} parent={parent} onClose={onClose} panelRef={{ current: null }} />);
}
const text = () => screen.getByTestId('agent-detail').textContent ?? '';

const fixture = () =>
  stateOf({
    changes: [change('add-auth', { title: 'Add auth', completed_tasks: 2, total_tasks: 5 })],
    agents: [
      agent('main'),
      agent('rev', {
        type: 'reviewer',
        model: 'claude-opus-4-5',
        change_id: 'add-auth',
        parent_source: 'inferred',
        status: 'done',
        started_at: '2026-11-30T10:00:00.000Z',
        ended_at: '2026-11-30T10:02:05.000Z',
        peak_context: 164_000,
        context_window: 200_000,
      }),
    ],
    messages: [
      message('m1', 'main', 'rev', 'Review the auth diff', 'msg.brief'),
      message('m2', 'other', 'main', 'unrelated', 'msg.report'),
      message('m3', 'rev', 'main', 'Looks fine, two nits', 'msg.report'),
    ],
  });

afterEach(() => setLang('en'));

describe('AgentDetail', () => {
  it('shows role, model, change, parent with its inferred label, timing, tasks, token usage, and the agent latest messages', () => {
    detail(fixture(), 'rev');
    expect(screen.getByRole('heading', { level: 3 }).textContent).toBe('reviewer');
    const t = text();
    expect(t).toContain('Rolereviewer');
    expect(t).toContain('Modelclaude-opus-4-5');
    expect(t).toContain('ChangeAdd auth');
    expect(t).toContain('ParentOrchestrator (link inferred)');
    expect(t).toContain('Duration2m 05s');
    expect(t).toContain('Tasks2 of 5 done in Add auth');
    expect(t).toContain('Token usage');
    expect(t).toContain('164,000 of 200,000 tokens');
    expect(screen.getByTestId('status-badge').textContent).toBe('Done');
    const msgs = [...screen.getByTestId('detail-messages').querySelectorAll('li')].map((li) => li.textContent);
    expect(msgs).toEqual(['Brief, main to revReview the auth diff', 'Report, rev to mainLooks fine, two nits']);
  });

  it('an unknown model, no context data, and no tasks read as such', () => {
    detail(stateOf({ agents: [agent('main'), agent('x', { type: 'worker' })] }), 'x');
    const t = text();
    expect(t).toContain('ModelUnknown');
    expect(t).toContain('Token usageNot available');
    expect(t).toContain('TasksNo task counts for this change');
    expect(t).toContain('ChangeUnassigned');
    expect(t).toContain('EndedNot ended');
    expect(screen.getByText('No messages for this agent yet')).toBeTruthy();
  });

  // crew-canvas › Exact model id: the card reads a family label, the detail row keeps the exact id.
  it('the Model row shows the exact id, not the family label', () => {
    detail(stateOf({ agents: [agent('main'), agent('x', { type: 'worker', model: 'claude-sonnet-4-5-20250929' })] }), 'x');
    expect(text()).toContain('Modelclaude-sonnet-4-5-20250929');
    expect(text()).not.toContain('Claude Sonnet');
  });

  it('the orchestrator has no parent', () => {
    detail(fixture(), 'main');
    expect(text()).toContain('ParentNone');
    expect(text()).toContain('RoleOrchestrator');
  });

  it('a run group lists each run with its status and the total run count', () => {
    const state = stateOf({
      agents: [
        agent('main'),
        agent('w1', { type: 'worker', group: 'w1', status: 'done', started_at: '2026-11-30T10:00:00.000Z', ended_at: '2026-11-30T10:00:10.000Z' }),
        agent('w2', { type: 'worker', group: 'w1', status: 'running', started_at: '2026-11-30T10:00:20.000Z' }),
      ],
      groups: [group('w1', ['w1', 'w2'], { type: 'worker' })],
    });
    detail(state, 'w1');
    const rows = [...screen.getByTestId('detail-members').querySelectorAll('li')].map((li) => li.textContent);
    expect(rows).toEqual(['Donew1', 'Runningw2']);
    expect(text()).toContain('Runs2');
    expect(text()).toContain('EndedNot ended'); // one member is still running
  });

  it('F2: a draft typed for one run of a group is dropped when the card shows the next run, so it is never posted to another agent', () => {
    const mk = (latest: string) =>
      stateOf({
        agents: [
          agent('main'),
          agent('w1', { type: 'worker', group: 'w1', status: 'done' }),
          agent('w2', { type: 'worker', group: 'w1', status: 'running' }),
        ],
        groups: [group('w1', ['w1', 'w2'], { type: 'worker', latest })],
      });
    const view = (state: ReturnType<typeof stateOf>) => {
      const m = buildCrew(state);
      return <AgentDetail card={m.cards.get('w1')!} state={state} parent={null} onClose={() => {}} panelRef={{ current: null }} />;
    };
    const { rerender } = render(view(mk('w1')));
    const box = () => screen.getByTestId('steer-text') as HTMLTextAreaElement;
    fireEvent.input(box(), { target: { value: 'Draft typed for run one' } });
    expect(box().value).toBe('Draft typed for run one');
    rerender(view(mk('w2')));
    expect(box().value).toBe('');
  });

  it('S4: a draft and an open Resend box written in one session are dropped when the view moves to another session, so a note is never posted to a session the user did not choose', async () => {
    const mk = (session: string) => {
      const st = stateOf({
        agents: [agent('main', { notes: [{ id: 'n1', text: 'Use the scratch database.', status: 'expired', via: 'agent.stop', queued_at: '2026-11-30T10:00:00.000Z', delivered_at: null }] })],
      });
      st.session.id = session;
      return st;
    };
    const view = (state: ReturnType<typeof stateOf>) => {
      const m = buildCrew(state);
      return <AgentDetail card={m.cards.get('main')!} state={state} parent={null} onClose={() => {}} panelRef={{ current: null }} />;
    };
    const { rerender } = render(view(mk('sess-a')));
    const box = () => screen.getAllByTestId('steer-text')[0] as HTMLTextAreaElement;
    fireEvent.input(box(), { target: { value: 'A draft for session A' } });
    fireEvent.click(screen.getByTestId('steer-resend'));
    expect(screen.getByTestId('steer-resend-form')).toBeTruthy();
    expect(box().value).toBe('A draft for session A');
    // Same session, same agent: the draft and the Resend box stay.
    rerender(view(mk('sess-a')));
    expect(box().value).toBe('A draft for session A');
    expect(screen.getByTestId('steer-resend-form')).toBeTruthy();
    // Another session whose orchestrator is also `main`: both are dropped.
    rerender(view(mk('sess-b')));
    expect(box().value).toBe('');
    expect(screen.queryByTestId('steer-resend-form')).toBeNull();
  });

  it('renders markup in a message or an agent type literally', () => {
    const bad = '<img src=x onerror=alert(1)>';
    const { container } = detail(
      stateOf({ agents: [agent('main'), agent('x', { type: bad })], messages: [message('m', 'x', 'main', bad)] }),
      'x',
    );
    expect(container.querySelector('img')).toBeNull();
    expect(container.querySelector('.sw-detail__txt')!.textContent).toBe(bad);
    expect(screen.getByRole('heading', { level: 3 }).textContent).toBe(bad);
  });

  it('the close button and Escape both call onClose', () => {
    const onClose = vi.fn();
    detail(fixture(), 'rev', onClose);
    screen.getByRole('button', { name: 'Close agent details' }).click();
    expect(onClose).toHaveBeenCalledTimes(1);
    screen.getByTestId('agent-detail').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it('latestMessages keeps the newest five, oldest first', () => {
    const s = stateOf({ messages: Array.from({ length: 9 }, (_, i) => message(`m${i}`, 'a', 'b', `t${i}`)) });
    expect(latestMessages(s, new Set(['a'])).map((m) => m.id)).toEqual(['m4', 'm5', 'm6', 'm7', 'm8']);
    expect(latestMessages(s, new Set(['z']))).toEqual([]);
  });
});

// crew-canvas › Detail drawer is a named dialog (FR-84, FR-85, SEC-09, ADR-080), task 2.2.
describe('AgentDetail as a drawer', () => {
  const view = (state: ReturnType<typeof stateOf>, key: string, modal: boolean, ref = { current: null as HTMLDialogElement | null }) => {
    const m = buildCrew(state);
    const c = m.cards.get(key)!;
    return <AgentDetail card={c} state={state} parent={c.parent === null ? null : (m.cards.get(c.parent) ?? null)} onClose={() => {}} panelRef={ref} modal={modal} />;
  };

  it('Name and role: a dialog named by the agent, with a heading of the same name and a visible Agent details eyebrow', () => {
    detail(fixture(), 'rev');
    const d = screen.getByRole('dialog', { name: 'reviewer' });
    expect(d.tagName).toBe('DIALOG');
    expect(d.getAttribute('data-testid')).toBe('agent-detail');
    expect(d.getAttribute('data-agent')).toBe('rev');
    expect(screen.getByRole('heading', { level: 3 }).textContent).toBe('reviewer');
    expect(d.querySelector('.sw-detail__eyebrow')!.textContent).toBe('Agent details');
    expect(screen.queryByRole('group', { name: 'reviewer' })).toBeNull();
  });

  it('Status as word and icon: a blocked agent shows Blocked and its icon', () => {
    detail(stateOf({ agents: [agent('main'), agent('b', { type: 'worker', status: 'blocked' })] }), 'b');
    const badge = screen.getByTestId('status-badge');
    expect(badge.textContent).toBe('Blocked');
    expect(badge.getAttribute('data-status')).toBe('blocked');
    expect(badge.querySelector('svg')).not.toBeNull();
  });

  it('Markup in a message: shown literally in the dialog, no element created', () => {
    const bad = '<img src=x onerror=alert(1)>';
    detail(stateOf({ agents: [agent('main'), agent('x')], messages: [message('m', 'x', 'main', bad)] }), 'x');
    const d = screen.getByRole('dialog');
    expect(d.querySelector('img')).toBeNull();
    expect(d.querySelector('.sw-detail__txt')!.textContent).toBe(bad);
  });

  it('is opened with show() when the window is wide and showModal() when it is narrow', () => {
    const show = vi.spyOn(HTMLDialogElement.prototype, 'show');
    const showModal = vi.spyOn(HTMLDialogElement.prototype, 'showModal');
    const s = fixture();
    const wide = render(view(s, 'rev', false));
    expect(show).toHaveBeenCalledTimes(1);
    expect(showModal).not.toHaveBeenCalled();
    expect((screen.getByTestId('agent-detail') as HTMLDialogElement).open).toBe(true);
    expect(screen.getByTestId('agent-detail').getAttribute('data-mode')).toBe('drawer');
    wide.unmount();
    render(view(s, 'rev', true));
    expect(showModal).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId('agent-detail').getAttribute('data-mode')).toBe('sheet');
  });

  it('Window narrows while open: the same dialog is reopened as a sheet, keeps its agent, and keeps focus inside it', () => {
    const show = vi.spyOn(HTMLDialogElement.prototype, 'show');
    const showModal = vi.spyOn(HTMLDialogElement.prototype, 'showModal');
    const ref = { current: null as HTMLDialogElement | null };
    const s = fixture();
    const { rerender } = render(view(s, 'rev', false, ref));
    const dialog = screen.getByTestId('agent-detail');
    const close = screen.getByRole('button', { name: 'Close agent details' });
    close.focus();
    rerender(view(s, 'rev', true, ref));
    expect(showModal).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId('agent-detail')).toBe(dialog);
    expect(dialog.getAttribute('data-agent')).toBe('rev');
    expect((dialog as HTMLDialogElement).open).toBe(true);
    expect(dialog.contains(document.activeElement)).toBe(true);
    rerender(view(s, 'rev', false, ref));
    expect(show).toHaveBeenCalledTimes(2);
    expect(dialog.getAttribute('data-agent')).toBe('rev');
    expect(dialog.contains(document.activeElement)).toBe(true);
  });

  it('a non-modal open leaves focus where it was; a missing dialog API still shows the content', () => {
    const outside = document.createElement('button');
    document.body.appendChild(outside);
    outside.focus();
    vi.spyOn(HTMLDialogElement.prototype, 'show').mockImplementation(function (this: HTMLDialogElement) {
      this.setAttribute('open', '');
      this.focus(); // what a browser's dialog focusing steps do
    });
    render(view(fixture(), 'rev', false));
    expect(document.activeElement).toBe(outside);
    outside.remove();
    cleanup();
    vi.restoreAllMocks();
    vi.spyOn(HTMLDialogElement.prototype, 'show').mockImplementation(() => {
      throw new Error('unsupported');
    });
    render(view(fixture(), 'rev', false));
    expect((screen.getByTestId('agent-detail') as HTMLDialogElement).open).toBe(true);
    expect(screen.getByRole('dialog', { name: 'reviewer' })).toBeTruthy();
  });

  it('a native cancel (Escape on a sheet) is the same close as the button, and is not left to the browser', () => {
    const onClose = vi.fn();
    detail(fixture(), 'rev', onClose);
    const cancel = new Event('cancel', { cancelable: true });
    screen.getByTestId('agent-detail').dispatchEvent(cancel);
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(cancel.defaultPrevented).toBe(true);
  });

  // crew-canvas › Detail drawer close button is an icon (FR-35, FR-82, FR-84).
  it('Name in both languages: the close button is named "Close agent details", then "Tutup detail agen" after a switch', () => {
    const { rerender } = detail(fixture(), 'rev');
    expect(screen.getByRole('button', { name: 'Close agent details' })).toBeTruthy();
    // The canvas re-renders the drawer on a language change (it calls useLang); here the test does.
    act(() => setLang('id'));
    const m = buildCrew(fixture());
    rerender(<AgentDetail card={m.cards.get('rev')!} state={fixture()} parent={m.cards.get('main')!} onClose={() => {}} panelRef={{ current: null }} />);
    expect(screen.getByRole('button', { name: 'Tutup detail agen' })).toBeTruthy();
    expect(screen.getByRole('button', { name: id['detail.close'] })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Close agent details' })).toBeNull();
  });

  it('Icon only: the close button has no visible text, holds one svg hidden from assistive technology, and has no tooltip', () => {
    detail(fixture(), 'rev');
    const b = screen.getByRole('button', { name: 'Close agent details' });
    expect(b.textContent).toBe('');
    expect(b.children).toHaveLength(1);
    expect(b.querySelectorAll('svg[aria-hidden="true"]')).toHaveLength(1);
    expect(b.querySelectorAll('svg')).toHaveLength(1);
    expect(b.getAttribute('aria-label')).toBe('Close agent details');
    expect(b.hasAttribute('title')).toBe(false);
    expect(b.getAttribute('type')).toBe('button');
    const { container } = render(<CloseIcon />);
    expect(container.querySelector('path')!.getAttribute('d')).toBe('M6 6l12 12M18 6L6 18');
  });

  it('Top-right placement: the button is in the top row with the Agent details eyebrow, before the agent name, and not in the head row', () => {
    detail(fixture(), 'rev');
    const d = screen.getByTestId('agent-detail');
    const top = d.querySelector('.sw-detail__top')!;
    const b = screen.getByRole('button', { name: 'Close agent details' });
    expect(b.parentElement).toBe(top);
    expect([...top.children].map((c) => c.tagName + '.' + c.className.split(' ').pop())).toEqual(['P.sw-detail__eyebrow', 'BUTTON.sw-detail__close']);
    expect(top.querySelector('.sw-detail__eyebrow')!.textContent).toBe('Agent details');
    expect(top.compareDocumentPosition(d.querySelector('h3')!) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(d.querySelector('.sw-detail__head')!.contains(b)).toBe(false);
    expect([...d.querySelector('.sw-detail__head')!.children].map((c) => c.tagName)).toEqual(['H3', 'SPAN']);
  });

  it('Keyboard: the close button is a native button, so Enter and Space close through onClose', () => {
    const onClose = vi.fn();
    detail(fixture(), 'rev', onClose);
    const b = screen.getByRole('button', { name: 'Close agent details' }) as HTMLButtonElement;
    expect(b.tagName).toBe('BUTTON');
    expect(b.disabled).toBe(false);
    b.click();
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('the drawer styles: tokens only, 160 ms slide on transform, a 44 px close target on the sheet, no hard-coded colour', () => {
    const css = srcFile('components/crew.css');
    const block = css.slice(css.indexOf('/* Agent detail drawer'), css.indexOf('.sw-detail__head'));
    expect(block).toMatch(/animation-duration:\s*160ms/);
    expect(block).toMatch(/translateX\(100%\)/);
    expect(block).toMatch(/box-shadow:\s*var\(--shadow-pop\)/);
    expect(block).toMatch(/min-height:\s*44px/);
    expect(block).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgb\(|hsl\(/);
    loadStyles();
    render(view(fixture(), 'rev', false));
    expect(getComputedStyle(screen.getByTestId('agent-detail')).animationDuration).toBe('160ms');
  });

  it('Target size: the close button is at least 32 px on the drawer and 44 px on the sheet, and the sheet rule comes later in the sheet and wins; the top row is a plain flex row that scrolls with the content', () => {
    const css = srcFile('components/crew.css');
    const rule = (sel: string, from = 0) => {
      const i = css.indexOf(`${sel} {`, from);
      return { at: i, body: css.slice(i, css.indexOf('}', i)) };
    };
    const sheet = css.indexOf('@media (max-width: 560px)');
    const base = rule('.sw-detail__close');
    expect(base.at).toBeGreaterThan(0);
    expect(base.at).toBeLessThan(sheet);
    expect(base.body).toMatch(/min-width:\s*32px/);
    expect(base.body).toMatch(/min-height:\s*32px/);
    expect(base.body).not.toMatch(/margin-left/);
    expect(base.body).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgb\(|hsl\(/);
    const narrow = rule('.sw-detail__close', sheet);
    expect(narrow.body).toMatch(/min-width:\s*44px/);
    expect(narrow.body).toMatch(/min-height:\s*44px/);
    // Nothing else sets the close button's size after the sheet block (it would override the 44 px).
    expect(css.indexOf('.sw-detail__close {', narrow.at + 1)).toBe(-1);
    const top = rule('.sw-detail__top');
    expect(top.body).toMatch(/display:\s*flex/);
    expect(top.body).toMatch(/justify-content:\s*space-between/);
    expect(top.body).toMatch(/align-items:\s*center/);
    expect(css).not.toMatch(/position:\s*sticky/);
    expect(top.body).not.toMatch(/sticky|position/);
    // The close button's right edge lines up with the zoom bar's last button on the drawer; the sheet keeps it inside the padding.
    expect(top.body).toMatch(/margin-inline-end:\s*calc\(var\(--space-4\) - var\(--space-6\)\)/);
    expect(rule('.sw-detail__top', sheet).body).toMatch(/margin-inline-end:\s*0/);
  });
});
