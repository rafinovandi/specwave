// Message lookup, language state, and locale-aware formatting.
//
// Every user-visible string, including ARIA labels and live-region text, is a
// key in en.json and id.json and goes through t() or tn(). `pnpm lint` checks
// that both files have the same keys and that no component renders a literal.
// Agent, tool, and OpenSpec text is data, not a message: render it as a text
// node as recorded, never as a key (SEC-09).
//
// Adopting it in a component:
//   - const label = t('area.thing');            // plain
//   - t('stream.count', { name, n: 3 })          // "{name}" and "{n}" slots; numbers are formatted
//   - tn('agents', n)                            // plural: keys agents.one, agents.other, ...
//   - formatNumber / formatDateTime / formatRelativeTime for numbers and times
//   - a component that skips re-rendering (memo, shouldComponentUpdate) must call useLang()
// The language changes at runtime with chooseLang(); App calls useLang(), so
// every component below it re-renders. Nothing here touches the event store or
// the stream. The server's `ui.language` setting arrives through
// setConfiguredLang(); a stored choice in this browser still wins.
import { useEffect, useState } from 'preact/hooks';
import en from './en.json';
import id from './id.json';
import {
  browserLanguages,
  configuredLang,
  DEFAULT_LANG,
  readStoredLang,
  resolveLang,
  storeLang,
  type Lang,
} from './locale';

export { LANGS, STORAGE_KEY, isLang, preferredLang, resolveLang } from './locale';
export type { Lang, LangSetting } from './locale';

export type MessageKey = keyof typeof en;
/** Base of a plural family: a key `X` for which `X.other` exists. */
export type PluralKey = { [K in MessageKey]: K extends `${infer B}.other` ? B : never }[MessageKey];
export type Params = Record<string, string | number>;
export type Catalogue = Partial<Record<string, string>>;

const catalogues: Record<Lang, Catalogue> = { en, id };

// Language state ------------------------------------------------------------

let current: Lang = DEFAULT_LANG;
let configured: unknown = 'auto';
const listeners = new Set<(l: Lang) => void>();

export function lang(): Lang {
  return current;
}

/** Applies a language: <html lang>, the document title, and subscribers. Does not store it. */
export function setLang(next: Lang): void {
  current = next;
  if (typeof document !== 'undefined') {
    document.documentElement.setAttribute('lang', next);
    document.title = t('app.title');
  }
  for (const fn of [...listeners]) fn(next);
}

/** The user's explicit pick (the header switcher): applied now and remembered in this browser. */
export function chooseLang(next: Lang): void {
  storeLang(next);
  setLang(next);
}

/** Calls fn on every language change; returns an unsubscribe. */
export function onLangChange(fn: (l: Lang) => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

function resolveNow(): Lang {
  return resolveLang({ stored: readStoredLang(), configured, preferred: browserLanguages() });
}

/**
 * Picks the starting language (stored choice, then `ui.language`, then the
 * browser, then English). Call once before the first render. Exports have no
 * server setting, so they follow the viewer's browser (FR-82).
 */
export function initLang(setting: unknown = configured): Lang {
  configured = setting;
  const next = resolveNow();
  setLang(next);
  return next;
}

/**
 * Records the server's `ui.language` when it arrives (from /v1/state session
 * settings). Changes the language only when this browser has no stored choice.
 */
export function setConfiguredLang(setting: unknown): void {
  configured = setting;
  if (readStoredLang() === null && configuredLang(setting) !== null) {
    const next = resolveNow();
    if (next !== current) setLang(next);
  }
}

/** Re-renders the calling component when the language changes. */
export function useLang(): Lang {
  const [value, setValue] = useState<Lang>(current);
  useEffect(() => {
    setValue(current); // a change between render and effect
    return onLangChange(setValue);
  }, []);
  return value;
}

// Lookup --------------------------------------------------------------------

function interpolate(template: string, params: Params | undefined, l: Lang): string {
  if (!params) return template;
  return template.replace(/\{(\w+)\}/g, (slot, name: string) => {
    const v = params[name];
    if (v === undefined) return slot;
    return typeof v === 'number' ? formatNumber(v, undefined, l) : v;
  });
}

/** Message for key in lang: that language, then English, then the key itself. */
export function translate(tables: Record<Lang, Catalogue>, l: Lang, key: string, params?: Params): string {
  return interpolate(tables[l][key] ?? tables.en[key] ?? key, params, l);
}

/** Message for key in the current language. `{name}` slots take values from params. */
export function t(key: MessageKey, params?: Params): string {
  return translate(catalogues, current, key, params);
}

const pluralRules = new Map<Lang, Intl.PluralRules>();

/** Plural category of count in l (`one`, `other`, ...). */
export function pluralCategory(count: number, l: Lang = current): Intl.LDMLPluralRule {
  let rules = pluralRules.get(l);
  if (!rules) pluralRules.set(l, (rules = new Intl.PluralRules(l)));
  return rules.select(count);
}

/** Plural lookup with explicit keys: `${base}.one`, `${base}.other`, ...; `{n}` is count. */
export function pluralTranslate(
  tables: Record<Lang, Catalogue>,
  l: Lang,
  base: string,
  count: number,
  params?: Params,
): string {
  const table = tables[l];
  const key = [`${base}.${pluralCategory(count, l)}`, `${base}.other`].find((k) => table[k] !== undefined) ?? `${base}.other`;
  return translate(tables, l, key, { n: count, ...params });
}

export function tn(base: PluralKey, count: number, params?: Params): string {
  return pluralTranslate(catalogues, current, base, count, params);
}

// Formatting ----------------------------------------------------------------

const cache = new Map<string, unknown>();
function cached<T>(kind: string, l: Lang, opts: object | undefined, make: () => T): T {
  const k = `${kind}|${l}|${opts ? JSON.stringify(opts) : ''}`;
  let v = cache.get(k) as T | undefined;
  if (v === undefined) cache.set(k, (v = make()));
  return v;
}

/** A number in the language's conventions (1,234.5 in English, 1.234,5 in Indonesian). */
export function formatNumber(n: number, opts?: Intl.NumberFormatOptions, l: Lang = current): string {
  return cached('n', l, opts, () => new Intl.NumberFormat(l, opts)).format(n);
}

const toDate = (v: Date | number | string): Date => (v instanceof Date ? v : new Date(v));

/** A date and time in the viewer's time zone. Returns an empty string for an invalid date. */
export function formatDateTime(
  v: Date | number | string,
  opts: Intl.DateTimeFormatOptions = { dateStyle: 'medium', timeStyle: 'short' },
  l: Lang = current,
): string {
  const d = toDate(v);
  return Number.isNaN(d.getTime()) ? '' : cached('d', l, opts, () => new Intl.DateTimeFormat(l, opts)).format(d);
}

/** A time of day with seconds, for message and event rows. */
export function formatTime(v: Date | number | string, l: Lang = current): string {
  return formatDateTime(v, { timeStyle: 'medium' }, l);
}

const UNITS: ReadonlyArray<[Intl.RelativeTimeFormatUnit, number]> = [
  ['second', 1000],
  ['minute', 60_000],
  ['hour', 3_600_000],
  ['day', 86_400_000],
];

/**
 * "5 minutes ago" / "5 menit yang lalu". `now` is a parameter so callers (and
 * tests) own the clock; pass the same value to every row of one render.
 */
export function formatRelativeTime(v: Date | number | string, now: number = Date.now(), l: Lang = current): string {
  const d = toDate(v).getTime();
  if (Number.isNaN(d)) return '';
  const diff = d - now;
  let [unit, size] = UNITS[0]!;
  for (const u of UNITS) if (Math.abs(diff) >= u[1]) [unit, size] = u;
  const rtf = cached('r', l, undefined, () => new Intl.RelativeTimeFormat(l, { numeric: 'auto' }));
  return rtf.format(Math.round(diff / size), unit);
}
