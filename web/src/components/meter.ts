// Pure helpers for the peak-context meter (FR-51, FR-52), kept out of the
// component so tests need no DOM.

export type MeterLevel = 'ok' | 'warning' | 'critical' | 'unknown';

/** Warning from 80% of the window, critical from 95% (FR-51). */
export const WARNING_PCT = 80;
export const CRITICAL_PCT = 95;

/**
 * The meter's level for a peak token count against the model's window. An
 * unknown window (0, as the projection writes it) is `unknown`: the count is
 * shown without a percentage. The comparison is on whole numbers, so 80% of
 * 200,000 is exactly 160,000 and 79.99% never rounds up into warning.
 */
export function meterLevel(peak: number, window: number): MeterLevel {
  if (!Number.isFinite(window) || window <= 0 || !Number.isFinite(peak)) return 'unknown';
  if (peak * 100 >= window * CRITICAL_PCT) return 'critical';
  if (peak * 100 >= window * WARNING_PCT) return 'warning';
  return 'ok';
}

/** Whether the meter shows at all: the projection writes 0 for "no data" (FR-52). */
export function meterVisible(peak: number): boolean {
  return Number.isFinite(peak) && peak > 0;
}

/** The share of the window in use, as a whole percentage (rounded down, so it agrees with the thresholds) clamped to 0..100 for the bar. */
export function meterPercent(peak: number, window: number): number {
  if (!Number.isFinite(window) || window <= 0 || !Number.isFinite(peak)) return 0;
  return Math.min(100, Math.max(0, Math.floor((peak * 100) / window)));
}
