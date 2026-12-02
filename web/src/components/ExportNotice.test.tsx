import { render, screen } from '@testing-library/preact';
import { afterEach, describe, expect, it } from 'vitest';
import en from '../i18n/en.json';
import id from '../i18n/id.json';
import { setLang } from '../i18n';
import { ExportNotice } from './ExportNotice';

// session-export › Content opt-in and Redacted by default (FR-71, FR-85):
// the page says which kind of export it is, as a word and an icon.
afterEach(() => setLang('en'));

describe('ExportNotice', () => {
  it('labels an export with content', () => {
    render(<ExportNotice content />);
    const notice = screen.getByTestId('export-notice');
    expect(notice.getAttribute('data-content')).toBe('true');
    expect(screen.getByTestId('export-label').textContent).toBe(en['export.label.content']);
    expect(notice.textContent).toContain(en['export.content']);
    expect(screen.getByRole('heading', { name: en['export.title'] })).toBeTruthy();
  });

  it('labels a redacted export', () => {
    render(<ExportNotice content={false} />);
    expect(screen.getByTestId('export-notice').getAttribute('data-content')).toBe('false');
    expect(screen.getByTestId('export-label').textContent).toBe(en['export.label.redacted']);
    expect(screen.getByTestId('export-notice').textContent).toContain(en['export.redacted']);
  });

  it('draws a different decorative icon for each kind, so colour is never the only cue', () => {
    const icons = [true, false].map((content) => {
      const { container, unmount } = render(<ExportNotice content={content} />);
      const svg = container.querySelector('svg.sw-icon')!;
      expect(svg.getAttribute('aria-hidden')).toBe('true');
      const html = svg.innerHTML;
      unmount();
      return html;
    });
    expect(icons[0]).not.toBe(icons[1]);
  });

  it('follows the language', () => {
    setLang('id');
    render(<ExportNotice content />);
    expect(screen.getByTestId('export-label').textContent).toBe(id['export.label.content']);
  });
});
