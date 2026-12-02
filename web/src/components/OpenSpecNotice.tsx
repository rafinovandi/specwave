import { useState } from 'preact/hooks';
import { t, type MessageKey } from '../i18n';
import type { OpenSpecStatus } from '../state/types';
import { Icon } from './icons';

/** Reason codes the poller reports (internal/enrich/openspec), with the sentence that explains each. */
const REASONS = new Map<string, MessageKey>([
  ['cli_missing', 'openspec.reason.cli_missing'],
  ['no_openspec_root', 'openspec.reason.no_openspec_root'],
  ['no_cwd', 'openspec.reason.no_cwd'],
  ['timeout', 'openspec.reason.timeout'],
  ['exit_error', 'openspec.reason.exit_error'],
  ['bad_json', 'openspec.reason.bad_json'],
  ['output_too_large', 'openspec.reason.output_too_large'],
  ['internal_error', 'openspec.reason.internal_error'],
]);

const NOTICES = new Map<string, MessageKey>([
  ['version_below_supported', 'openspec.notice.version_below_supported'],
  ['version_above_tested', 'openspec.notice.version_above_tested'],
  ['version_unknown', 'openspec.notice.version_unknown'],
]);

/** The session says the OpenSpec CLI could not be read (FR-25). Before the first reconciliation the state is "". */
export function openspecUnavailable(status: OpenSpecStatus): boolean {
  return status.state === 'unavailable';
}

const WarnIcon = () => (
  <Icon>
    <path d="M12 4l9 16H3z" />
    <path d="M12 10v4.5M12 17.2v.1" />
  </Icon>
);

const InfoIcon = () => (
  <Icon>
    <circle cx="12" cy="12" r="8.5" />
    <path d="M12 11v5M12 8v.1" />
  </Icon>
);

/**
 * The OpenSpec notices of a session (FR-25, FR-26). When the CLI is
 * unavailable, a notice with the reason replaces the pipeline; an untested
 * version gets a dismissible notice that blocks nothing. The reason and the
 * notice code come from the server and are shown as text nodes only (SEC-09):
 * a reason with markup characters is displayed literally.
 */
export function OpenSpecNotice({ status }: { status: OpenSpecStatus }) {
  const [dismissed, setDismissed] = useState<ReadonlySet<string>>(() => new Set());
  const noticeKey = `${status.notice}|${status.version}`;
  const unavailable = openspecUnavailable(status);
  const explain = REASONS.get(status.reason);
  const message = NOTICES.get(status.notice);
  const showVersion = status.notice !== '' && !dismissed.has(noticeKey);
  if (!unavailable && !showVersion) return null;
  return (
    <div class="sw-notices" data-testid="openspec-notices">
      {unavailable && (
        <div class="sw-notice sw-notice--warn" data-notice="unavailable" role="group" aria-labelledby="openspec-unavailable-title">
          <span class="sw-notice__icon">
            <WarnIcon />
          </span>
          <div class="sw-notice__body">
            <p class="sw-notice__title" id="openspec-unavailable-title">
              {t('openspec.unavailable')}
            </p>
            {explain !== undefined && <p>{t(explain)}</p>}
            {status.reason !== '' && (
              <p class="sw-notice__reason" data-testid="openspec-reason">
                {t('openspec.reason', { reason: status.reason })}
              </p>
            )}
            <p class="sw-notice__hint">{t('openspec.unavailable.hint')}</p>
          </div>
        </div>
      )}
      {showVersion && (
        <div class="sw-notice sw-notice--info" data-notice="version" role="group" aria-label={t('openspec.notice.label')}>
          <span class="sw-notice__icon">
            <InfoIcon />
          </span>
          <div class="sw-notice__body">
            <p data-testid="openspec-version-notice">
              {message === undefined ? t('openspec.notice.other', { notice: status.notice }) : t(message, { version: status.version })}
            </p>
          </div>
          <button type="button" class="sw-btn sw-notice__dismiss" onClick={() => setDismissed(new Set(dismissed).add(noticeKey))}>
            {t('openspec.dismiss')}
          </button>
        </div>
      )}
    </div>
  );
}
