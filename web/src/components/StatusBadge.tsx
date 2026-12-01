import { t, type MessageKey } from '../i18n';
import { Icon } from './icons';

/** Agent, stage, and note statuses (ARCHITECTURE §6, FR-85). */
export type Status = 'queued' | 'running' | 'blocked' | 'done' | 'failed' | 'delivered' | 'expired';

export const STATUSES: readonly Status[] = ['queued', 'running', 'blocked', 'done', 'failed', 'delivered', 'expired'];

// Colour family per status. Colour only tints the badge: the word and the icon carry the meaning.
const TONE: Record<Status, 'run' | 'wait' | 'block' | 'done' | 'fail'> = {
  queued: 'wait',
  running: 'run',
  blocked: 'block',
  done: 'done',
  failed: 'fail',
  delivered: 'done',
  expired: 'wait',
};

const ICONS: Record<Status, () => preact.JSX.Element> = {
  queued: () => (
    <Icon>
      <circle cx="12" cy="12" r="8" />
      <path d="M12 8v4l2.5 2" />
    </Icon>
  ),
  running: () => (
    <Icon>
      <path d="M8 5.5v13l10-6.5z" />
    </Icon>
  ),
  blocked: () => (
    <Icon>
      <circle cx="12" cy="12" r="8" />
      <path d="M9.5 9.5v5M14.5 9.5v5" />
    </Icon>
  ),
  done: () => (
    <Icon>
      <circle cx="12" cy="12" r="8" />
      <path d="M8.5 12.5l2.5 2.5 4.5-5" />
    </Icon>
  ),
  failed: () => (
    <Icon>
      <circle cx="12" cy="12" r="8" />
      <path d="M9 9l6 6M15 9l-6 6" />
    </Icon>
  ),
  delivered: () => (
    <Icon>
      <path d="M4 12.5l4 4 5-9M11.5 15.5l1 1 7-9" />
    </Icon>
  ),
  expired: () => (
    <Icon>
      <circle cx="12" cy="12" r="8" />
      <path d="M12 8v4l-2.5 2M5.5 18.5l13-13" />
    </Icon>
  ),
};

/**
 * A status as an icon and a translated word (FR-85). The word is the visible
 * text, so the badge's accessible name is the word; the icon is decorative.
 */
export function StatusBadge({ status }: { status: Status }) {
  const Glyph = ICONS[status];
  return (
    <span class={`sw-status sw-status--${TONE[status]}`} data-status={status}>
      <Glyph />
      <span class="sw-status__word">{t(`status.${status}` satisfies MessageKey)}</span>
    </span>
  );
}
