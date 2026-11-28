import { describe, expect, it } from 'vitest';
import en from './en.json';
import id from './id.json';
import { setLang, t } from '.';

describe('i18n', () => {
  it('en and id have the same keys, all non-empty', () => {
    expect(Object.keys(id).sort()).toEqual(Object.keys(en).sort());
    for (const [k, v] of [...Object.entries(en), ...Object.entries(id)]) expect(v.trim(), k).not.toBe('');
  });

  it('looks up the current language', () => {
    expect(t('theme.dark')).toBe('Dark');
    setLang('id');
    expect(t('theme.dark')).toBe('Gelap');
  });
});
