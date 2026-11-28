import { t } from '../i18n';
import { EmptyState } from './EmptyState';
import { StreamIcon } from './icons';
import { Region } from './Region';

/** Message stream (FR-80): hand-offs between agents, newest last. Empty until live state arrives (change add-ui-live-state). */
export function MessageStream() {
  const title = t('stream.title');
  return (
    <Region id="stream" index="07" title={title} className="sw-region--stream">
      <EmptyState id="stream" icon={<StreamIcon />} title={t('stream.empty')} hint={t('stream.hint')} region={title} />
    </Region>
  );
}
