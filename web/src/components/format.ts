// Small formatting helpers shared by the crew components. Every word comes
// from the i18n catalogs; these only fill {placeholders} and lay out numbers
// and times.
import { formatDateTime, formatNumber, t, type MessageKey } from '../i18n';

/** t(key) with each {name} replaced by vars[name]. */
export function fmt(key: MessageKey, vars: Record<string, string | number>): string {
  return t(key, vars);
}

/** A whole number in the current language's grouping. */
export function formatCount(n: number): string {
  return formatNumber(n);
}

/** A clock time (HH:MM:SS, 24 hour) in the viewer's time zone, or "" when the time is missing. */
export function formatClock(iso: string | null): string {
  if (iso === null) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return formatDateTime(d, { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
}

/** A span such as "42s", "3m 05s", or "1h 12m", or "" when either end is missing or the span is negative. */
export function formatDuration(from: string | null, to: string | null): string {
  if (from === null || to === null) return '';
  const ms = Date.parse(to) - Date.parse(from);
  if (!Number.isFinite(ms) || ms < 0) return '';
  const s = Math.floor(ms / 1000);
  if (s < 60) return fmt('duration.s', { s });
  const m = Math.floor(s / 60);
  if (m < 60) return fmt('duration.ms', { m, s: String(s % 60).padStart(2, '0') });
  return fmt('duration.hm', { h: Math.floor(m / 60), m: String(m % 60).padStart(2, '0') });
}
