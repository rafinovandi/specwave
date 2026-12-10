import { act, fireEvent, render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { setLang } from '../i18n';
import { createObservable } from '../state/observable';
import { CanvasZoomBar } from './CanvasZoomBar';
import type { ZoomControls } from './useCanvasZoom';

// crew-canvas-zoom › Zoom controls without a gesture (FR-39, FR-82, FR-84), task 4.1.
afterEach(() => setLang('en'));

function setup(level = 1) {
  const zoom = createObservable(level);
  const announced = createObservable<number | null>(null);
  const controls: ZoomControls = { zoomIn: vi.fn(), zoomOut: vi.fn(), reset: vi.fn(), fit: vi.fn() };
  const view = render(<CanvasZoomBar controls={controls} announced={announced} zoom={zoom} />);
  return { zoom, announced, controls, view };
}

describe('CanvasZoomBar', () => {
  it('is a labelled group of four buttons, the level showing as a percentage', () => {
    setup(0.75);
    const group = screen.getByRole('group', { name: 'Zoom' });
    const buttons = [...group.querySelectorAll('button')];
    expect(buttons.map((b) => b.getAttribute('aria-label'))).toEqual(['Zoom out', '75%, reset zoom to 100%', 'Zoom in', 'Fit the whole crew in the canvas']);
    expect(buttons[1]!.textContent).toBe('75%');
    // WCAG 2.5.3: the accessible name of the level button starts with its visible text.
    expect(buttons[1]!.getAttribute('aria-label')!.startsWith('75%')).toBe(true);
    expect(buttons.every((b) => b.getAttribute('type') === 'button')).toBe(true);
  });

  it('routes each button to its action', () => {
    const { controls } = setup(1);
    fireEvent.click(screen.getByTestId('zoom-out'));
    fireEvent.click(screen.getByTestId('zoom-in'));
    fireEvent.click(screen.getByTestId('zoom-level'));
    fireEvent.click(screen.getByTestId('zoom-fit'));
    expect(controls.zoomOut).toHaveBeenCalledTimes(1);
    expect(controls.zoomIn).toHaveBeenCalledTimes(1);
    expect(controls.reset).toHaveBeenCalledTimes(1);
    expect(controls.fit).toHaveBeenCalledTimes(1);
  });

  it('Limits shown on the buttons: zoom out is aria-disabled at 25% and still focusable; zoom in stays enabled', () => {
    const { controls } = setup(0.25);
    const out = screen.getByTestId('zoom-out');
    expect(out.getAttribute('aria-disabled')).toBe('true');
    expect(out.hasAttribute('disabled')).toBe(false);
    out.focus();
    expect(document.activeElement).toBe(out);
    fireEvent.click(out);
    expect(controls.zoomOut).not.toHaveBeenCalled();
    expect(screen.getByTestId('zoom-in').getAttribute('aria-disabled')).toBeNull();
    fireEvent.click(screen.getByTestId('zoom-in'));
    expect(controls.zoomIn).toHaveBeenCalledTimes(1);
  });

  it('zoom in is aria-disabled at 200% and ignores activation', () => {
    const { controls } = setup(2);
    const inn = screen.getByTestId('zoom-in');
    expect(inn.getAttribute('aria-disabled')).toBe('true');
    fireEvent.click(inn);
    expect(controls.zoomIn).not.toHaveBeenCalled();
    expect(screen.getByTestId('zoom-out').getAttribute('aria-disabled')).toBeNull();
  });

  it('follows the level and says the level politely when told to', () => {
    const { zoom, announced } = setup(1);
    const live = screen.getByTestId('crew-zoom-live');
    expect(live.getAttribute('role')).toBe('status');
    expect(live.textContent).toBe('');
    act(() => {
      zoom.set(1.1);
      announced.set(1.1);
    });
    expect(screen.getByTestId('zoom-level').textContent).toBe('110%');
    expect(live.textContent).toBe('Zoom 110%');
  });

  it('Bahasa Indonesia: the label, every name, and the announced level are in Indonesian', () => {
    const { zoom, announced } = setup(0.5);
    act(() => setLang('id'));
    const group = screen.getByRole('group', { name: 'Perbesaran' });
    expect([...group.querySelectorAll('button')].map((b) => b.getAttribute('aria-label'))).toEqual([
      'Perkecil',
      '50%, kembalikan perbesaran ke 100%',
      'Perbesar',
      'Muat seluruh kru di kanvas',
    ]);
    act(() => {
      zoom.set(0.75);
      announced.set(0.75);
    });
    expect(screen.getByTestId('crew-zoom-live').textContent).toBe('Perbesaran 75%');
  });

  it('writes no storage', () => {
    setup(1);
    expect(localStorage.length).toBe(0);
    expect(sessionStorage.length).toBe(0);
  });
});
