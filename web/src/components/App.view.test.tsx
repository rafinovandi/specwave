import { act, render, screen } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it } from 'vitest';
import { selection } from '../state/selection';
import { dashboardView, requestCrewFocus, takeCrewFocus } from '../state/view';
import { App } from './App';

// change-board › Board and crew as two views of one page (FR-76, FR-80), tasks 3.3 and 3.4.
const regions = (): string[] => [...document.querySelectorAll('[data-region]')].map((el) => el.getAttribute('data-region')!);

afterEach(() => {
  dashboardView.set('crew');
  selection.follow();
  takeCrewFocus();
});

describe('App views', () => {
  it('starts in the crew view with every FR-80 region', () => {
    render(<App />);
    expect(regions()).toEqual(['inbox', 'switcher', 'board', 'pipeline', 'crew', 'detail', 'stream']);
    expect(screen.getByTestId('view-toggle').getAttribute('data-view')).toBe('crew');
  });

  it('the board view swaps the pipeline, crew canvas, and stream for the lanes, and back', async () => {
    const user = userEvent.setup();
    render(<App />);
    await user.click(screen.getByTestId('view-toggle'));
    expect(screen.getByTestId('view-toggle').getAttribute('data-view')).toBe('board');
    expect(regions()).toEqual(['inbox', 'switcher', 'board']);
    await user.click(screen.getByTestId('view-toggle'));
    expect(regions()).toEqual(['inbox', 'switcher', 'board', 'pipeline', 'crew', 'detail', 'stream']);
  });

  it('opening a change from a card shows the crew view and focuses its first heading', () => {
    render(<App />);
    act(() => {
      dashboardView.set('board');
    });
    expect(document.getElementById('pipeline-title')).toBeNull();
    act(() => {
      selection.select('add-auth');
      requestCrewFocus();
      dashboardView.set('crew');
    });
    expect(document.activeElement).toBe(document.getElementById('pipeline-title'));
    expect(takeCrewFocus()).toBe(false); // taken once
  });

  it('switching with the header toggle moves no focus to the content', async () => {
    const user = userEvent.setup();
    render(<App />);
    const toggle = screen.getByTestId('view-toggle');
    await user.click(toggle);
    await user.click(toggle);
    expect(document.activeElement).toBe(toggle);
  });
});
