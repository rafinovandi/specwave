// String, count, and time helpers shared by the reducer. Each mirrors a Go
// rule in internal/project (testdata/sessions/README.md, "Projection rules a
// port must match" and "TypeScript parity hazards").

/** Content strings (cwd, activity, tool, command, message text) are cut to this many code points. */
export const MAX_TEXT = 2000;
/** Identifier strings are cut to this many code points. */
export const MAX_IDENT = 256;

const LONE_SURROGATE = /[\uD800-\uDBFF](?![\uDC00-\uDFFF])|(?<![\uD800-\uDBFF])[\uDC00-\uDFFF]/g;

/**
 * Replaces every unpaired UTF-16 surrogate with U+FFFD. encoding/json reads
 * an unpaired `\ud800`..`\udfff` escape as U+FFFD; JSON.parse keeps the lone
 * unit, which would count and compare differently. Call this before cutting.
 */
export function wellFormed(s: string): string {
  return s.replace(LONE_SURROGATE, '\uFFFD');
}

/**
 * Cuts s to at most n Unicode code points and reports whether it cut. A cut
 * result is built by join, so it is a new string and never keeps the input
 * alive. s must be well formed.
 */
export function truncate(s: string, n: number): { text: string; cut: boolean } {
  // Fewer UTF-16 units than the limit means fewer code points too.
  if (s.length <= n) return { text: s, cut: false };
  const points = Array.from(s);
  if (points.length <= n) return { text: s, cut: false };
  return { text: points.slice(0, n).join(''), cut: true };
}

export function limit(s: string, n: number): string {
  return truncate(s, n).text;
}

/** Orders two strings by code point, as Go orders UTF-8 bytes. Both must be well formed. */
export function compareCodePoints(a: string, b: string): number {
  let i = 0;
  let j = 0;
  while (i < a.length && j < b.length) {
    const x = a.codePointAt(i) ?? 0;
    const y = b.codePointAt(j) ?? 0;
    if (x !== y) return x < y ? -1 : 1;
    i += x > 0xffff ? 2 : 1;
    j += y > 0xffff ? 2 : 1;
  }
  if (i < a.length) return 1;
  if (j < b.length) return -1;
  return 0;
}

// RFC 3339 as event.ts is written: date, time with optional fraction, offset.
const RFC3339 = /^(\d{4})-(\d{2})-(\d{2})[Tt](\d{2}):(\d{2}):(\d{2})(?:\.(\d+))?([Zz]|[+-]\d{2}:\d{2})$/;
const DAYS = [31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31];

/** Go's zero time.Time (0001-01-01T00:00:00Z) in epoch milliseconds. It projects as null. */
export const ZERO_TIME_MS = utcMillis(1, 1, 1, 0, 0, 0, 0);

function utcMillis(y: number, mo: number, d: number, h: number, mi: number, s: number, ms: number): number {
  const date = new Date(0);
  // setUTCFullYear keeps years 0..99 as they are; Date.UTC would add 1900.
  date.setUTCFullYear(y, mo - 1, d);
  date.setUTCHours(h, mi, s, ms);
  return date.getTime();
}

/**
 * Reads an event time the way Go stores it (project.stamp): UTC, whole
 * milliseconds (finer digits are dropped), and null when the value is empty,
 * is not RFC 3339, is Go's zero time, or has a UTC year outside 0000-9999.
 */
export function stamp(value: unknown): string | null {
  if (typeof value !== 'string') return null;
  const m = RFC3339.exec(value);
  if (!m) return null;
  const [y, mo, d, h, mi, s] = [m[1], m[2], m[3], m[4], m[5], m[6]].map(Number) as [
    number, number, number, number, number, number,
  ];
  const leap = (y % 4 === 0 && y % 100 !== 0) || y % 400 === 0;
  if (mo < 1 || mo > 12 || d < 1 || d > (DAYS[mo - 1] ?? 0) + (mo === 2 && leap ? 1 : 0)) return null;
  if (h > 23 || mi > 59 || s > 59) return null;
  const ms = Number(((m[7] ?? '') + '000').slice(0, 3));
  let at = utcMillis(y, mo, d, h, mi, s, ms);
  const zone = m[8] as string;
  if (zone !== 'Z' && zone !== 'z') {
    const sign = zone.startsWith('-') ? -1 : 1;
    const hh = Number(zone.slice(1, 3));
    const mm = Number(zone.slice(4, 6));
    if (hh > 23 || mm > 59) return null;
    at -= sign * (hh * 60 + mm) * 60_000;
  }
  const year = new Date(at).getUTCFullYear();
  if (at === ZERO_TIME_MS || year < 0 || year > 9999) return null;
  return new Date(at).toISOString();
}

/** A stored time as epoch milliseconds; null reads as Go's zero time, as when Go decodes `null`. */
export function millis(t: string | null): number {
  return t === null ? ZERO_TIME_MS : Date.parse(t);
}
