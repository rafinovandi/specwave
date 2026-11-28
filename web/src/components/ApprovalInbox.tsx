import { t } from '../i18n';
import { EmptyState } from './EmptyState';
import { InboxIcon } from './icons';
import { Region } from './Region';

/** Approval inbox (FR-80): pending permission requests. Empty until live state arrives (change add-ui-live-state). */
export function ApprovalInbox() {
  const title = t('inbox.title');
  return (
    <Region id="inbox" index="01" title={title} className="sw-region--inbox">
      <EmptyState id="inbox" icon={<InboxIcon />} title={t('inbox.empty')} hint={t('inbox.hint')} region={title} variant="inline" />
    </Region>
  );
}
