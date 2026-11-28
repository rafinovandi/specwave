// Minimal message lookup. Every user-visible string, including ARIA labels,
// comes from en.json or id.json. Runtime language switching and the
// ui.language setting arrive with change add-ui-i18n; until then the shell
// renders English.
import en from './en.json';
import id from './id.json';

export type MessageKey = keyof typeof en;
export type Lang = 'en' | 'id';

const tables: Record<Lang, Record<MessageKey, string>> = { en, id };
let current: Lang = 'en';

export function setLang(lang: Lang): void {
  current = lang;
}

export function lang(): Lang {
  return current;
}

/** Returns the message for key in the current language, falling back to English. */
export function t(key: MessageKey): string {
  return tables[current][key] ?? en[key];
}
