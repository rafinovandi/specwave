import { t, type MessageKey } from '../i18n';
import { Icon } from './icons';

/** The agent and stage statuses plus `paused` (FR-6C): what the crew canvas shows. */
export type BadgeStatus = 'queued' | 'running' | 'blocked' | 'done' | 'failed' | 'paused';

/** Agent, stage, and note statuses (ARCHITECTURE §6, FR-85). */
export type Status = BadgeStatus | 'delivered' | 'expired';

export const BADGE_STATUSES: readonly BadgeStatus[] = ['queued', 'running', 'blocked', 'done', 'failed', 'paused'];

export const STATUSES: readonly Status[] = [...BADGE_STATUSES, 'delivered', 'expired'];

// Colour family per status. Colour only tints the badge: the word and the icon carry the meaning.
const TONE: Record<Status, 'run' | 'wait' | 'block' | 'done' | 'fail'> = {
  queued: 'wait',
  running: 'run',
  blocked: 'block',
  done: 'done',
  failed: 'fail',
  paused: 'wait',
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
  paused: () => (
    <Icon>
      <path d="M9 6v12M15 6v12" />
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

/** The word for a status, in the current language. */
export function statusWord(status: Status): string {
  return t(`status.${status}` satisfies MessageKey);
}

type Props = {
  status: Status;
  /** How many members have this status (a run group's summary); omitted for one. */
  count?: number;
  /** Id of the element holding the word, so a parent can name itself from it. */
  id?: string;
};

/**
 * A status as an icon and a translated word (FR-85). The word is the visible
 * text, so the badge's accessible name is the word; the icon is decorative.
 */
export function StatusBadge({ status, count, id }: Props) {
  const Glyph = ICONS[status];
  const word = statusWord(status);
  return (
    <span class={`sw-status sw-status--${TONE[status]}`} data-status={status} data-testid="status-badge" id={id}>
      <Glyph />
      <span class="sw-status__word">{count !== undefined && count > 1 ? t('card.member', { status: word, n: count }) : word}</span>
    </span>
  );
}
