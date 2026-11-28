import { cleanup } from '@testing-library/preact';
import { afterEach, beforeEach } from 'vitest';
import { setLang } from '../i18n';
import { resetMedia } from './dom';

beforeEach(() => {
  resetMedia();
  setLang('en');
});

afterEach(() => {
  cleanup();
  window.localStorage.clear();
  document.documentElement.removeAttribute('data-theme');
  for (const el of document.head.querySelectorAll('style[data-test-css]')) el.remove();
});
