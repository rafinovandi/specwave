import { cleanup } from '@testing-library/preact';
import { afterEach, beforeEach } from 'vitest';
import { setLang } from '../i18n';
import { resetMedia } from './dom';

// A test file can opt out of the DOM with `@vitest-environment node` (seam.test.ts).
const dom = typeof window !== 'undefined';

beforeEach(() => {
  if (!dom) return;
  resetMedia();
  setLang('en');
});

afterEach(() => {
  if (!dom) return;
  cleanup();
  window.localStorage.clear();
  document.documentElement.removeAttribute('data-theme');
  for (const el of document.head.querySelectorAll('style[data-test-css]')) el.remove();
});
