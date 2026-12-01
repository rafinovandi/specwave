import { act, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { emptyState } from '../state/store';
import { liveStore } from '../state/live';
import { agent, sixWay, stateOf } from '../test/crew';
import { App } from './App';

// crew-canvas wired into the dashboard: the canvas follows the live store (add-ui-live-state).
afterEach(() => {
  liveStore.replace(emptyState());
  setLang('en');
});

describe('CrewCanvas in the dashboard', () => {
  it('shows the empty region until agents arrive, then one card per agent, and follows later changes', async () => {
    render(<App />);
    expect(screen.queryAllByTestId('agent-card')).toHaveLength(0);
    expect(screen.getByText('No agents yet')).toBeTruthy();
    await act(async () => {
      liveStore.replace(sixWay());
      await new Promise((r) => setTimeout(r, 40));
    });
    expect(screen.getAllByTestId('agent-card')).toHaveLength(7);
    const s = stateOf({ agents: [agent('main'), agent('only', { type: 'only', status: 'failed' })] });
    await act(async () => {
      liveStore.replace(s);
      await new Promise((r) => setTimeout(r, 40));
    });
    expect(screen.getAllByTestId('agent-card')).toHaveLength(2);
    expect(screen.getAllByTestId('status-badge').map((b) => b.textContent)).toContain('Failed');
  });

  // dashboard-i18n › Translated statuses keep word and icon: the canvas re-renders in the chosen language.
  it('shows card and detail words in Bahasa Indonesia after the language changes, without touching the store', async () => {
    liveStore.replace(sixWay());
    render(<App />);
    await act(async () => {
      await new Promise((r) => setTimeout(r, 40));
    });
    const before = liveStore.getState();
    const words = (): string[] => screen.getAllByTestId('status-badge').map((b) => b.textContent ?? '');
    expect(words().every((w) => Object.values(en).includes(w) || w.startsWith('Running'))).toBe(true);
    await act(async () => {
      setLang('id');
    });
    expect(liveStore.getState()).toBe(before);
    expect(screen.getByText(id['crew.title'])).toBeTruthy();
    const idWords = new Set(Object.values(id));
    expect(words().every((w) => idWords.has(w) || /x\d+$/.test(w))).toBe(true);
    expect(screen.getAllByText(id['crew.orchestrator']).length).toBeGreaterThan(0);
  });
});
