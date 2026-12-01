import { describe, expect, it, vi } from 'vitest';
import en from './en.json';
import id from './id.json';
import {
  chooseLang,
  formatDateTime,
  formatNumber,
  formatRelativeTime,
  initLang,
  lang,
  pluralTranslate,
  resolveLang,
  setConfiguredLang,
  setLang,
  STORAGE_KEY,
  t,
  tn,
  translate,
} from '.';

const setBrowser = (languages: string[]) => vi.spyOn(navigator, 'languages', 'get').mockReturnValue(languages);

describe('catalogue', () => {
  it('en and id have the same keys, all non-empty', () => {
    expect(Object.keys(id).sort()).toEqual(Object.keys(en).sort());
    for (const [k, v] of [...Object.entries(en), ...Object.entries(id)]) expect(v.trim(), k).not.toBe('');
  });

  it('looks up the current language', () => {
    expect(t('theme.dark')).toBe('Dark');
    setLang('id');
    expect(t('theme.dark')).toBe('Gelap');
  });

  it('keeps stage ids untranslated in both languages', () => {
    for (const s of ['explore', 'propose', 'specs', 'design', 'tasks', 'apply', 'verify', 'archive'] as const) {
      expect(id[`stage.${s}`]).toBe(en[`stage.${s}`]);
    }
  });
});

// dashboard-i18n task 2.1: lookup, missing-key fallback to English, plurals.
describe('translate', () => {
  const tables = {
    en: { hi: 'Hello {name}', only: 'English only', 'a.one': '{n} agent', 'a.other': '{n} agents', num: 'Total {n}' },
    id: { hi: 'Halo {name}', 'a.other': '{n} agen', num: 'Total {n}' },
  };

  it('interpolates {name} slots and leaves unknown slots visible', () => {
    expect(translate(tables, 'en', 'hi', { name: 'Ana' })).toBe('Hello Ana');
    expect(translate(tables, 'id', 'hi', { name: 'Ana' })).toBe('Halo Ana');
    expect(translate(tables, 'en', 'hi')).toBe('Hello {name}');
  });

  it('does not interpret $ patterns in values', () => {
    expect(translate(tables, 'en', 'hi', { name: '$& $1' })).toBe('Hello $& $1');
  });

  it('falls back to English for a key missing in id, then to the key', () => {
    expect(translate(tables, 'id', 'only')).toBe('English only');
    expect(translate(tables, 'id', 'nope.key')).toBe('nope.key');
  });

  it('formats number params in the language', () => {
    expect(translate(tables, 'en', 'num', { n: 1234.5 })).toBe('Total 1,234.5');
    expect(translate(tables, 'id', 'num', { n: 1234.5 })).toBe('Total 1.234,5');
  });

  it('picks plural forms with Intl.PluralRules', () => {
    expect(pluralTranslate(tables, 'en', 'a', 1)).toBe('1 agent');
    expect(pluralTranslate(tables, 'en', 'a', 0)).toBe('0 agents');
    expect(pluralTranslate(tables, 'en', 'a', 2)).toBe('2 agents');
    // Indonesian has one category; .other is used for every count.
    expect(pluralTranslate(tables, 'id', 'a', 1)).toBe('1 agen');
    expect(pluralTranslate(tables, 'id', 'a', 5)).toBe('5 agen');
  });

  it('tn() reads the current catalogue', () => {
    // No shipped plural family yet: the base name resolves to itself through .other.
    expect(tn('nope' as never, 2)).toBe('nope.other');
  });
});

// dashboard-i18n › Initial language from configuration (task 2.2).
describe('resolveLang', () => {
  it.each([
    ['en setting', { configured: 'en', preferred: ['id-ID'] }, 'en'],
    ['id setting', { configured: 'id', preferred: ['en-US'] }, 'id'],
    ['auto with id-ID', { configured: 'auto', preferred: ['id-ID', 'en'] }, 'id'],
    ['auto with fr-FR', { configured: 'auto', preferred: ['fr-FR'] }, 'en'],
    ['auto skips unsupported tags', { configured: 'auto', preferred: ['fr-FR', 'id'] }, 'id'],
    ['auto with legacy in code', { configured: 'auto', preferred: ['in-ID'] }, 'id'],
    ['auto with nothing', { configured: 'auto', preferred: [] }, 'en'],
    ['no setting (an export)', { preferred: ['id-ID'] }, 'id'],
    ['invalid setting', { configured: 'fr', preferred: ['id'] }, 'id'],
    ['stored choice wins over config', { stored: 'en', configured: 'id', preferred: ['id'] }, 'en'],
    ['invalid stored choice is ignored', { stored: 'xx', configured: 'id' }, 'id'],
  ] as const)('%s', (_, input, expected) => {
    expect(resolveLang(input)).toBe(expected);
  });
});

describe('initLang, chooseLang, setConfiguredLang', () => {
  it('auto with an Indonesian browser renders Indonesian and sets <html lang>', () => {
    setBrowser(['id-ID', 'en']);
    expect(initLang('auto')).toBe('id');
    expect(lang()).toBe('id');
    expect(document.documentElement.getAttribute('lang')).toBe('id');
    expect(t('inbox.title')).toBe('Kotak persetujuan');
  });

  it('auto with an unsupported browser language renders English', () => {
    setBrowser(['fr-FR']);
    expect(initLang('auto')).toBe('en');
    expect(document.documentElement.getAttribute('lang')).toBe('en');
  });

  it('an export has no server setting and follows the viewer, whatever was recorded', () => {
    setBrowser(['id']);
    expect(initLang(undefined)).toBe('id');
  });

  it('a chosen language is stored, applied at once, and wins on the next load', () => {
    setBrowser(['en-US']);
    initLang('en');
    chooseLang('id');
    expect(window.localStorage.getItem(STORAGE_KEY)).toBe('id');
    expect(lang()).toBe('id');
    setLang('en'); // a fresh page load
    expect(initLang('en')).toBe('id');
  });

  it('the server setting arriving later changes the language only without a stored choice', () => {
    setBrowser(['en-US']);
    initLang('auto');
    setConfiguredLang('id');
    expect(lang()).toBe('id');
    chooseLang('en');
    setConfiguredLang('id');
    expect(lang()).toBe('en');
  });

  it('works when storage is unavailable', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('denied');
    });
    expect(() => chooseLang('id')).not.toThrow();
    expect(lang()).toBe('id');
  });

  it('never stores anything but the language under its key', () => {
    chooseLang('id');
    expect(Object.keys(window.localStorage)).toEqual([STORAGE_KEY]);
    expect(STORAGE_KEY).toBe('specwave.lang');
  });
});

describe('formatting', () => {
  it('formats numbers by language', () => {
    expect(formatNumber(1234567.5, undefined, 'en')).toBe('1,234,567.5');
    expect(formatNumber(1234567.5, undefined, 'id')).toBe('1.234.567,5');
    setLang('id');
    expect(formatNumber(0.5, { style: 'percent' })).toBe('50%');
  });

  it('formats dates by language, and returns "" for an invalid date', () => {
    const d = new Date(Date.UTC(2026, 10, 30, 12, 0, 0));
    const opts = { dateStyle: 'long', timeZone: 'UTC' } as const;
    expect(formatDateTime(d, opts, 'en')).toBe('November 30, 2026');
    expect(formatDateTime(d, opts, 'id')).toBe('30 November 2026');
    expect(formatDateTime('not a date')).toBe('');
  });

  it('formats relative times against an explicit now', () => {
    const now = Date.UTC(2026, 10, 30, 12, 0, 0);
    expect(formatRelativeTime(now - 5 * 60_000, now, 'en')).toBe('5 minutes ago');
    expect(formatRelativeTime(now - 5 * 60_000, now, 'id')).toBe('5 menit yang lalu');
    expect(formatRelativeTime(now + 2 * 3_600_000, now, 'en')).toBe('in 2 hours');
    expect(formatRelativeTime(now - 3 * 86_400_000, now, 'en')).toBe('3 days ago');
    expect(formatRelativeTime(now, now, 'en')).toBe('now');
    expect(formatRelativeTime('bad', now)).toBe('');
  });
});
