import { render, screen } from '@testing-library/preact';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { createObservable } from '../state/observable';
import type { DashboardView } from '../state/view';
import { ViewToggle } from './ViewToggle';

// change-board › header view toggle (FR-76, FR-84, task 3.4).
describe('ViewToggle', () => {
  it('names the current view as a word and switches by keyboard, Enter and Space', async () => {
    const view = createObservable<DashboardView>('crew');
    const user = userEvent.setup();
    render(<ViewToggle view={view} />);
    const button = screen.getByTestId('view-toggle');
    expect(button.getAttribute('data-view')).toBe('crew');
    expect(button.textContent).toBe('View: Crew');
    expect(button.querySelector('svg')).not.toBeNull(); // word and icon
    await user.tab();
    expect(document.activeElement).toBe(button);
    await user.keyboard('{Enter}');
    expect(view.get()).toBe('board');
    expect(screen.getByRole('button', { name: 'View: All changes' })).toBe(button);
    await user.keyboard(' ');
    expect(view.get()).toBe('crew');
    expect(button.textContent).toBe('View: Crew');
  });
});
