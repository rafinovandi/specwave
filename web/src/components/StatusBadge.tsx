import { t, type MessageKey } from '../i18n';
import { Icon } from './icons';

/**
 * The states a badge shows on the crew canvas: the five agent and stage
 * statuses, `paused` (FR-6C), and `unknown`, a workflow run with no end
 * signal (FR-36).
 */
export type BadgeStatus = 'queued' | 'running' | 'blocked' | 'done' | 'failed' | 'paused' | 'unknown';

/** Agent, stage, workflow run, and note statuses (ARCHITECTURE §6, FR-85). */
export type Status = BadgeStatus | 'delivered' | 'expired' | 'withdrawn';

export const BADGE_STATUSES: readonly BadgeStatus[] = ['queued', 'running', 'blocked', 'done', 'failed', 'paused', 'unknown'];

export const STATUSES: readonly Status[] = [...BADGE_STATUSES, 'delivered', 'expired', 'withdrawn'];

// Colour family per status. Colour only tints the badge: the word and the icon carry the meaning.
const TONE: Record<Status, 'run' | 'wait' | 'block' | 'done' | 'fail'> = {
  queued: 'wait',
  running: 'run',
  blocked: 'block',
  done: 'done',
  failed: 'fail',
  paused: 'wait',
  unknown: 'wait',
  delivered: 'done',
  expired: 'wait',
  withdrawn: 'wait',
};

// One shape per status (FR-85); `unknown` is a question mark in a circle.
// Colour is a second cue, never the only one.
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
  // A note taken back: an arrow curling back out of a tray.
  withdrawn: () => (
    <Icon>
      <path d="M9 8L5 12l4 4" />
      <path d="M5 12h9a5 5 0 0 1 5 5" />
    </Icon>
  ),
  unknown: () => (
    <Icon>
      <circle cx="12" cy="12" r="8" />
      <path d="M9.6 9.6a2.5 2.5 0 1 1 3.4 2.3c-.6.3-1 .8-1 1.5v.6M12 16.6v.1" />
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
  /**
   * Adds a decorative turning ring beside the icon of a `running` status (crew cards only, FR-30). The
   * icon, the word, and the accessible name do not change; CSS stops the ring under reduced motion.
   */
  spin?: boolean;
};

/**
 * A status as an icon and a translated word (FR-85). The word is the visible
 * text, so the badge's accessible name is the word; the icon is decorative.
 */
export function StatusBadge({ status, count, id, spin = false }: Props) {
  const Glyph = ICONS[status];
  const word = statusWord(status);
  return (
    <span class={`sw-status sw-status--${TONE[status]}`} data-status={status} data-testid="status-badge" id={id}>
      <Glyph />
      {spin && status === 'running' && <span class="sw-status__ring" aria-hidden="true" />}
      <span class="sw-status__word">{count !== undefined && count > 1 ? t('card.member', { status: word, n: count }) : word}</span>
    </span>
  );
}

/**
 * A request's status in the approval inbox: a word and an icon, never colour
 * alone (FR-85). Each kind has its own icon shape, so the status reads with
 * colour removed. Kinds follow the inbox vocabulary: pending, approved,
 * denied, expired (sent to the terminal), released, resolved, gone, closed.
 */
export type RequestKind = 'pending' | 'approved' | 'denied' | 'expired' | 'released' | 'resolved' | 'gone' | 'closed';

export const REQUEST_KINDS: readonly RequestKind[] = ['pending', 'approved', 'denied', 'expired', 'released', 'resolved', 'gone', 'closed'];

/** The status colour pair each kind draws from (tokens only). */
const REQUEST_TONE: Record<RequestKind, 'block' | 'done' | 'fail' | 'wait'> = {
  pending: 'block',
  approved: 'done',
  denied: 'fail',
  expired: 'wait',
  released: 'wait',
  resolved: 'wait',
  gone: 'wait',
  closed: 'wait',
};

// `expired` has its own word here: a request that timed out went to the terminal prompt, which a note that expired did not.
const REQUEST_WORD: Record<RequestKind, MessageKey> = {
  pending: 'status.pending',
  approved: 'status.approved',
  denied: 'status.denied',
  expired: 'status.requestExpired',
  released: 'status.released',
  resolved: 'status.resolved',
  gone: 'status.gone',
  closed: 'status.closed',
};

/** The word a request kind shows, for announcements that name an outcome. */
export const requestWord = (kind: RequestKind): string => t(REQUEST_WORD[kind]);

const REQUEST_ICONS: Record<RequestKind, () => preact.JSX.Element> = {
  // An open circle with clock hands: waiting for you.
  pending: () => (
    <Icon>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M12 7.5V12l3 2" />
    </Icon>
  ),
  // A check in a circle.
  approved: () => (
    <Icon>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M8.2 12.4l2.7 2.7 5-5.6" />
    </Icon>
  ),
  // A cross in a circle.
  denied: () => (
    <Icon>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M9 9l6 6M15 9l-6 6" />
    </Icon>
  ),
  // An hourglass: time ran out.
  expired: () => (
    <Icon>
      <path d="M7 4h10M7 20h10" />
      <path d="M8 4c0 4 4 5 4 8s-4 4-4 8M16 4c0 4-4 5-4 8s4 4 4 8" />
    </Icon>
  ),
  // An arrow leaving a box: handed back to the terminal.
  released: () => (
    <Icon>
      <path d="M5 12h10" />
      <path d="M11 7l5 5-5 5" />
      <path d="M19 5v14" />
    </Icon>
  ),
  // Two stacked lines: settled somewhere else.
  resolved: () => (
    <Icon>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M8 10h8M8 14h8" />
    </Icon>
  ),
  // A dashed circle: no longer held.
  gone: () => (
    <Icon>
      <circle cx="12" cy="12" r="8.5" stroke-dasharray="3 3" />
    </Icon>
  ),
  // A dot in a circle: closed with an outcome Specwave does not interpret.
  closed: () => (
    <Icon>
      <circle cx="12" cy="12" r="8.5" />
      <circle cx="12" cy="12" r="1.6" />
    </Icon>
  ),
};

export function RequestBadge({ kind }: { kind: RequestKind }) {
  const Glyph = REQUEST_ICONS[kind];
  return (
    <span class={`sw-status sw-status--${REQUEST_TONE[kind]}`} data-status={kind} data-testid="status-badge">
      <Glyph />
      <span class="sw-status__word">{requestWord(kind)}</span>
    </span>
  );
}
