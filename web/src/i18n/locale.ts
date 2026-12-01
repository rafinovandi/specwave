// Locale selection, with no state of its own: which languages exist, how the
// starting language is chosen, and the one browser-storage key this module
// uses. The live value and the lookup are in ./index.ts.
import { NAME } from '../brand';

export type Lang = 'en' | 'id';

/** Supported languages, in the order the switcher shows them. */
export const LANGS: readonly Lang[] = ['en', 'id'];

/** The `ui.language` setting (TRD §7.3): a language, or `auto` for the browser's. */
export type LangSetting = Lang | 'auto';

export const DEFAULT_LANG: Lang = 'en';

/** localStorage key for the language the user picked in this browser. */
export const STORAGE_KEY = `${NAME}.lang`;

export const isLang = (v: unknown): v is Lang => v === 'en' || v === 'id';

/** Narrows a configured value to a language; anything else (including `auto`) is null. */
export function configuredLang(v: unknown): Lang | null {
  return isLang(v) ? v : null;
}

/**
 * The first browser-preferred language tag that is English or Indonesian, or
 * null when none is (FR-82). `in` is the legacy code for Indonesian that some
 * browsers still report.
 */
export function preferredLang(preferred: readonly string[]): Lang | null {
  for (const tag of preferred) {
    const primary = tag.trim().toLowerCase().split(/[-_]/, 1)[0];
    if (primary === 'en') return 'en';
    if (primary === 'id' || primary === 'in') return 'id';
  }
  return null;
}

export type ResolveInput = {
  /** The choice stored in this browser, if any. */
  stored?: unknown;
  /** `ui.language` from the server, if it has arrived. */
  configured?: unknown;
  /** `navigator.languages`. */
  preferred?: readonly string[];
};

/**
 * The language to start in: a stored choice wins, then `ui.language`; `auto`
 * (or no setting, as in an export) follows the browser, then English.
 */
export function resolveLang({ stored, configured, preferred = [] }: ResolveInput): Lang {
  return (
    configuredLang(stored) ?? configuredLang(configured) ?? preferredLang(preferred) ?? DEFAULT_LANG
  );
}

function storage(): Storage | null {
  try {
    return window.localStorage;
  } catch {
    return null; // storage disabled: the choice lasts for this page only
  }
}

/** The language stored in this browser, or null. */
export function readStoredLang(): Lang | null {
  try {
    return configuredLang(storage()?.getItem(STORAGE_KEY));
  } catch {
    return null;
  }
}

/** Remembers a language choice in this browser. */
export function storeLang(lang: Lang): void {
  try {
    storage()?.setItem(STORAGE_KEY, lang);
  } catch {
    // quota or privacy mode: the choice still applies to this page
  }
}

/** `navigator.languages`, falling back to `navigator.language`. */
export function browserLanguages(): readonly string[] {
  if (typeof navigator === 'undefined') return [];
  return navigator.languages?.length ? navigator.languages : navigator.language ? [navigator.language] : [];
}
