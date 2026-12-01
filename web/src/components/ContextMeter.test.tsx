import { render, screen } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import { setLang } from '../i18n';
import { ContextMeter } from './ContextMeter';

// crew-canvas › Peak context meter (FR-51, FR-52), task 2.3.
const meter = () => screen.getByTestId('context-meter');

describe('ContextMeter', () => {
  it('Warning threshold: 82% shows the warning state, the word Warning, and a flag icon', () => {
    render(<ContextMeter peak={164_000} window={200_000} />);
    expect(meter().getAttribute('data-level')).toBe('warning');
    expect(meter().textContent).toContain('Peak context');
    expect(meter().textContent).toContain('82%');
    const flag = meter().querySelector('.sw-meter__flag')!;
    expect(flag.textContent).toBe('Warning');
    expect(flag.querySelector('svg')).not.toBeNull();
    const track = meter().querySelector('[role="meter"]')!;
    expect(track.getAttribute('aria-label')).toBe('Peak context');
    expect(track.getAttribute('aria-valuetext')).toBe('164,000 of 200,000 tokens (82%), Warning');
    expect(track.getAttribute('aria-valuenow')).toBe('164000');
  });

  it('critical shows the word Critical with a different icon from warning', () => {
    const { container, rerender } = render(<ContextMeter peak={164_000} window={200_000} />);
    const warn = container.querySelector('.sw-meter__flag svg')!.innerHTML;
    rerender(<ContextMeter peak={192_000} window={200_000} />);
    expect(meter().getAttribute('data-level')).toBe('critical');
    expect(container.querySelector('.sw-meter__flag')!.textContent).toBe('Critical');
    expect(container.querySelector('.sw-meter__flag svg')!.innerHTML).not.toBe(warn);
  });

  it('below 80% shows the percentage and no flag', () => {
    const { container } = render(<ContextMeter peak={40_000} window={200_000} />);
    expect(meter().getAttribute('data-level')).toBe('ok');
    expect(meter().textContent).toContain('20%');
    expect(container.querySelector('.sw-meter__flag')).toBeNull();
  });

  it('Window unknown: the token count without a denominator or percentage', () => {
    const { container } = render(<ContextMeter peak={12_345} window={0} />);
    expect(meter().getAttribute('data-level')).toBe('unknown');
    expect(meter().textContent).toBe('Peak context12,345 tokens');
    expect(meter().textContent).not.toContain('%');
    expect(container.querySelector('[role="meter"]')).toBeNull();
  });

  it('Meter unavailable: no data hides the meter rather than showing zero', () => {
    const { container } = render(<ContextMeter peak={0} window={200_000} />);
    expect(container.innerHTML).toBe('');
  });

  it('the label and the level words come from the catalog', () => {
    setLang('id');
    render(<ContextMeter peak={164_000} window={200_000} />);
    expect(meter().textContent).toContain('Konteks puncak');
    expect(meter().querySelector('.sw-meter__flag')!.textContent).toBe('Peringatan');
  });
});
