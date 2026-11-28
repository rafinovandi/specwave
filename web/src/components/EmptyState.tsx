import type { ComponentChildren } from 'preact';
import { useState } from 'preact/hooks';
import { t } from '../i18n';
import { ChevronIcon } from './icons';

type Props = {
  /** Region id; the hint gets `${id}-hint`. */
  id: string;
  icon: ComponentChildren;
  title: string;
  hint: string;
  /** Region name, appended to the control's accessible name so each is unique. The
   * name starts with the visible text (WCAG 2.5.3 Label in Name). */
  region: string;
  variant?: 'block' | 'inline';
};

/**
 * Labelled empty state with one control: a disclosure that explains what
 * the region will show. Text is rendered as text nodes only (SEC-09).
 */
export function EmptyState({ id, icon, title, hint, region, variant = 'block' }: Props) {
  const [open, setOpen] = useState(false);
  const hintId = `${id}-hint`;
  return (
    <div class={`sw-empty sw-empty--${variant}`} data-empty={id}>
      <span class="sw-empty__icon" aria-hidden="true">
        {icon}
      </span>
      <p class="sw-empty__title">{title}</p>
      <button
        type="button"
        class="sw-disclosure"
        aria-expanded={open ? 'true' : 'false'}
        aria-controls={hintId}
        aria-label={`${t('empty.more')}: ${region}`}
        onClick={() => setOpen((v) => !v)}
      >
        <ChevronIcon />
        <span>{t('empty.more')}</span>
      </button>
      <p id={hintId} class="sw-empty__hint" hidden={!open}>
        {hint}
      </p>
    </div>
  );
}
