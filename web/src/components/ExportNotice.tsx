import type { ComponentChildren } from 'preact';
import { t } from '../i18n';

function Glyph({ children }: { children: ComponentChildren }) {
  return (
    <svg class="sw-icon" viewBox="0 0 24 24" width="16" height="16" aria-hidden="true" focusable="false">
      {children}
    </svg>
  );
}

// Two shapes, so the kind of export reads without colour (FR-85): a page
// with lines for an export with content, a page with a bar across it for a
// redacted one.
const ContentIcon = () => (
  <Glyph>
    <path d="M7 3.5h7l4 4v13H7z" />
    <path d="M10 11h5M10 14h5M10 17h3" />
  </Glyph>
);

const RedactedIcon = () => (
  <Glyph>
    <path d="M7 3.5h7l4 4v13H7z" />
    <path d="M9.5 13h6.5" stroke-width="3" />
  </Glyph>
);

/**
 * The banner of an exported page (add-html-export, FR-71): it says the page
 * is an export, and whether it includes content, as a word and an icon.
 */
export function ExportNotice({ content }: { content: boolean }) {
  return (
    <section class="sw-export" data-testid="export-notice" data-content={content ? 'true' : 'false'} aria-labelledby="export-title">
      <h2 id="export-title" class="sw-export__title">
        {t('export.title')}
      </h2>
      <span class={`sw-export__label sw-export__label--${content ? 'content' : 'redacted'}`} data-testid="export-label">
        {content ? <ContentIcon /> : <RedactedIcon />}
        {content ? t('export.label.content') : t('export.label.redacted')}
      </span>
      <p class="sw-export__text">{content ? t('export.content') : t('export.redacted')}</p>
    </section>
  );
}
