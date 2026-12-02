import { act, render, screen, within } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { createSelection } from '../state/selection';
import { createStore, type Store } from '../state/store';
import type { OpenSpecStatus, State } from '../state/types';
import { agent, stateOf } from '../test/crew';
import { emulateReducedMotion, loadStyles, srcFile } from '../test/dom';
import { changeAt, withStages } from '../test/stages';
import { CrewCanvasView } from './CrewCanvas';
import { StagePipeline } from './StagePipeline';

// stage-pipeline-view capability (tasks 3.1 to 3.3; FR-23, FR-25, FR-26, FR-85, SEC-09, NFR-09).
const newStore = (initial: State): Store => createStore({ initial, schedule: (cb) => cb() });
const spec = (over: Partial<OpenSpecStatus> = {}): OpenSpecStatus => ({ state: 'available', reason: '', version: '', notice: '', ...over });
const withSpec = (s: State, over: Partial<OpenSpecStatus>): State => ({ ...s, openspec: spec(over) });
const steps = () => screen.getAllByTestId('stage-step');
const step = (name: string) => steps().find((s) => s.getAttribute('data-stage') === name)!;
const words = (el: HTMLElement) => within(el).getByTestId('status-badge').textContent;

describe('StagePipeline', () => {
  it('Change in apply: four done stages, apply running and current, the rest queued', () => {
    const c = withStages('add-billing', { explore: 'done', propose: 'done', specs: 'done', design: 'done', apply: 'running' }, { completed_tasks: 3, total_tasks: 8 });
    render(<StagePipeline store={newStore(stateOf({ changes: [c] }))} source={createSelection()} />);
    expect(steps().map((s) => s.getAttribute('data-stage'))).toEqual(['explore', 'propose', 'specs', 'design', 'tasks', 'apply', 'verify', 'archive']);
    expect(steps().filter((s) => s.getAttribute('data-status') === 'done')).toHaveLength(4);
    expect(step('apply').getAttribute('data-status')).toBe('running');
    expect(step('apply').getAttribute('aria-current')).toBe('step');
    expect(steps().filter((s) => s.hasAttribute('aria-current'))).toHaveLength(1);
    expect(['tasks', 'verify', 'archive'].map((n) => step(n).getAttribute('data-status'))).toEqual(['queued', 'queued', 'queued']);
    expect(screen.getByRole('list').tagName).toBe('OL');
  });

  it('shows every status as a word and its own icon, never by colour alone', () => {
    const c = withStages('c', { explore: 'done', propose: 'running', specs: 'blocked', design: 'failed' });
    render(<StagePipeline store={newStore(stateOf({ changes: [c] }))} source={createSelection()} />);
    expect(['explore', 'propose', 'specs', 'design', 'tasks'].map((n) => words(step(n)))).toEqual(['Done', 'Running', 'Blocked', 'Failed', 'Queued']);
    const shapes = new Set(steps().map((s) => s.querySelector('svg')!.innerHTML));
    expect(shapes.size).toBe(5);
    for (const s of steps()) expect(s.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
  });

  it('Blocked stage: shows the word "Blocked" and the blocked icon', () => {
    const c = changeAt('c', 'tasks', 'blocked');
    render(<StagePipeline store={newStore(stateOf({ changes: [c] }))} source={createSelection()} />);
    expect(words(step('tasks'))).toBe('Blocked');
    expect(step('tasks').querySelector('svg path')?.getAttribute('d')).toBe('M9.5 9.5v5M14.5 9.5v5');
    expect(step('tasks').getAttribute('aria-current')).toBe('step');
  });

  it('Progress shown: 3 of 8 tasks on apply, nowhere else, and not when no tasks are known', () => {
    const c = changeAt('c', 'apply', 'running', { completed_tasks: 3, total_tasks: 8 });
    const { rerender } = render(<StagePipeline store={newStore(stateOf({ changes: [c] }))} source={createSelection()} />);
    expect(within(step('apply')).getByText('3 / 8')).toBeTruthy();
    expect(screen.getAllByTestId('stage-progress')).toHaveLength(1);
    rerender(<StagePipeline store={newStore(stateOf({ changes: [changeAt('c', 'apply', 'running')] }))} source={createSelection()} />);
    expect(screen.queryByTestId('stage-progress')).toBeNull();
  });

  it('archived fixture: every stage done, archive current', () => {
    const c = changeAt('old', 'archive', 'done', { archived: true });
    render(<StagePipeline store={newStore(stateOf({ changes: [c] }))} source={createSelection()} />);
    expect(steps().every((s) => s.getAttribute('data-status') === 'done')).toBe(true);
    expect(step('archive').getAttribute('aria-current')).toBe('step');
  });

  it('follows the switcher\'s selection and shows the empty state with no change', () => {
    const store = newStore(stateOf());
    const source = createSelection();
    render(<StagePipeline store={store} source={source} />);
    expect(document.querySelector('[data-empty="pipeline"]')).not.toBeNull();
    act(() => store.replace(stateOf({ changes: [changeAt('a', 'apply', 'running'), changeAt('b', 'explore', 'running', { order: 1 })] })));
    expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('b');
    act(() => source.select('a'));
    expect(screen.getByTestId('stage-pipeline').getAttribute('data-change')).toBe('a');
    expect(screen.getByText('Stages of a')).toBeTruthy();
  });

  it('names the change by its id and its title when they differ (FR-23), as text', () => {
    const c = changeAt('c', 'apply', 'running', { title: '<b>Bold</b> title' });
    render(<StagePipeline store={newStore(stateOf({ changes: [c] }))} source={createSelection()} />);
    expect(screen.getByText('Stages of <b>Bold</b> title (c)')).toBeTruthy();
    expect(document.querySelector('.sw-pipeline b')).toBeNull();
  });

  it('shows the id once when the title is empty or equal to it', () => {
    const c = changeAt('c', 'apply', 'running', { title: 'c' });
    render(<StagePipeline store={newStore(stateOf({ changes: [c] }))} source={createSelection()} />);
    expect(screen.getByText('Stages of c')).toBeTruthy();
  });

  it('is in Bahasa Indonesia after the language changes', () => {
    const c = changeAt('c', 'tasks', 'blocked');
    render(<StagePipeline store={newStore(stateOf({ changes: [c] }))} source={createSelection()} />);
    act(() => setLang('id'));
    expect(words(step('tasks'))).toBe(id['status.blocked']);
    expect(screen.getByText(id['pipeline.title'])).toBeTruthy();
    expect(screen.getByText(id['pipeline.current'])).toBeTruthy();
  });
});

// stage-pipeline-view › OpenSpec unavailable notice and Version notice (FR-25, FR-26), task 3.2.
describe('OpenSpec notices', () => {
  const base = (): State => stateOf({ agents: [agent('main'), agent('a1', { change_id: 'c' })], changes: [changeAt('c', 'apply', 'running')] });

  it('CLI missing: hides the pipeline, explains why, and the crew canvas still renders', () => {
    const s = withSpec(base(), { state: 'unavailable', reason: 'cli_missing' });
    const store = newStore(s);
    const source = createSelection();
    render(
      <>
        <StagePipeline store={store} source={source} />
        <CrewCanvasView state={s} changeId="c" />
      </>,
    );
    expect(screen.queryByTestId('stage-pipeline')).toBeNull();
    expect(screen.getAllByTestId('agent-card').length).toBeGreaterThan(0);
    expect(screen.getByText(en['openspec.unavailable'])).toBeTruthy();
    expect(screen.getByText(en['openspec.reason.cli_missing'])).toBeTruthy();
    expect(screen.getByTestId('openspec-reason').textContent).toBe('Reason: cli_missing');
  });

  it('Reason rendered as text: markup characters are shown literally and create no element', () => {
    const reason = '<img src=x onerror=alert(1)><script>boom()</script> &amp;';
    const store = newStore(withSpec(base(), { state: 'unavailable', reason }));
    const { container } = render(<StagePipeline store={store} source={createSelection()} />);
    expect(screen.getByTestId('openspec-reason').textContent).toBe(`Reason: ${reason}`);
    expect(container.querySelector('img, script')).toBeNull();
    expect(container.querySelector('[data-testid="openspec-reason"] *')).toBeNull();
  });

  it('a reason such as __proto__ is just text', () => {
    const store = newStore(withSpec(base(), { state: 'unavailable', reason: '__proto__' }));
    render(<StagePipeline store={store} source={createSelection()} />);
    expect(screen.getByTestId('openspec-reason').textContent).toBe('Reason: __proto__');
  });

  it('shows the pipeline before the first reconciliation (state is empty)', () => {
    render(<StagePipeline store={newStore(withSpec(base(), { state: '' }))} source={createSelection()} />);
    expect(screen.getByTestId('stage-pipeline')).toBeTruthy();
    expect(screen.queryByTestId('openspec-notices')).toBeNull();
  });

  it('Untested version: a dismissible notice names the version and the pipeline stays usable', async () => {
    const store = newStore(withSpec(base(), { version: '9.1.0', notice: 'version_above_tested' }));
    render(<StagePipeline store={store} source={createSelection()} />);
    expect(screen.getByTestId('openspec-version-notice').textContent).toContain('OpenSpec 9.1.0');
    expect(screen.getByTestId('stage-pipeline')).toBeTruthy();
    await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }));
    expect(screen.queryByTestId('openspec-version-notice')).toBeNull();
    expect(screen.getByTestId('stage-pipeline')).toBeTruthy();
  });

  it('shows each notice code, and an unknown one as its own text', () => {
    for (const notice of ['version_below_supported', 'version_unknown']) {
      const { unmount } = render(<StagePipeline store={newStore(withSpec(base(), { version: '0.5', notice }))} source={createSelection()} />);
      expect(screen.getByTestId('openspec-version-notice').textContent).toBe(en[`openspec.notice.${notice}` as keyof typeof en].replace('{version}', '0.5'));
      unmount();
    }
    render(<StagePipeline store={newStore(withSpec(base(), { notice: '<b>x</b>' }))} source={createSelection()} />);
    expect(screen.getByTestId('openspec-version-notice').textContent).toBe('OpenSpec notice: <b>x</b>');
  });

  it('has a sentence for every reason code the server sends, in both languages', () => {
    for (const code of ['cli_missing', 'no_openspec_root', 'no_cwd', 'timeout', 'exit_error', 'bad_json', 'output_too_large', 'internal_error']) {
      expect(en[`openspec.reason.${code}` as keyof typeof en]).toBeTruthy();
      expect(id[`openspec.reason.${code}` as keyof typeof id]).toBeTruthy();
    }
  });
});

// stage-pipeline-view › Stage advances with reduced motion, task 3.3 (NFR-09).
describe('stage announcements and motion', () => {
  const running = (): State => stateOf({ changes: [changeAt('c', 'apply', 'running')] });
  const done = (): State => stateOf({ changes: [changeAt('c', 'archive', 'done')] });

  it('announces a stage status change once, and nothing for the first render', () => {
    emulateReducedMotion('reduce');
    const store = newStore(running());
    render(<StagePipeline store={store} source={createSelection()} />);
    const live = screen.getByTestId('pipeline-announce');
    expect(live.getAttribute('role')).toBe('status');
    expect(live.textContent).toBe('');
    act(() => store.replace(stateOf({ changes: [changeAt('c', 'verify', 'queued')] })));
    expect(live.textContent).toBe('c: apply is now Done');
  });

  it('reads the new status in the current language', () => {
    const store = newStore(running());
    render(<StagePipeline store={store} source={createSelection()} />);
    act(() => store.replace(stateOf({ changes: [changeAt('c', 'verify', 'queued')] })));
    act(() => setLang('id'));
    expect(screen.getByTestId('pipeline-announce').textContent).toBe(`c: apply sekarang ${id['status.done']}`);
  });

  it('does not announce when the selection moves to another change', () => {
    const store = newStore(stateOf({ changes: [changeAt('a', 'apply', 'running'), changeAt('b', 'explore', 'done', { order: 1 })] }));
    const source = createSelection();
    render(<StagePipeline store={store} source={source} />);
    act(() => source.select('a'));
    expect(screen.getByTestId('pipeline-announce').textContent).toBe('');
  });

  it('Stage advances with reduced motion: steps have no transition or animation, and the new status is in the live region', () => {
    emulateReducedMotion('reduce');
    loadStyles();
    const style = document.createElement('style');
    style.setAttribute('data-test-css', '');
    style.textContent = srcFile('components/pipeline.css');
    document.head.appendChild(style);
    const store = newStore(running());
    render(<StagePipeline store={store} source={createSelection()} />);
    act(() => store.replace(done()));
    for (const s of steps()) {
      const cs = getComputedStyle(s);
      expect(cs.transitionDuration, s.getAttribute('data-stage')!).toMatch(/^0s(, 0s)*$/);
      expect(cs.animationDuration).toMatch(/^0s(, 0s)*$/);
    }
    expect(screen.getByTestId('pipeline-announce').textContent).not.toBe('');
  });

  it('control: steps do transition when motion is allowed', () => {
    loadStyles();
    const style = document.createElement('style');
    style.setAttribute('data-test-css', '');
    style.textContent = srcFile('components/pipeline.css');
    document.head.appendChild(style);
    render(<StagePipeline store={newStore(running())} source={createSelection()} />);
    expect(getComputedStyle(steps()[0]!).transitionDuration).toBe('160ms');
  });
});
