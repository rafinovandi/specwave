import { t } from '../i18n';
import { EmptyState } from './EmptyState';
import { ChangesIcon } from './icons';
import { Region } from './Region';

/** Change switcher (FR-80): OpenSpec changes with counts. Empty until live state arrives (change add-ui-live-state). */
export function ChangeSwitcher() {
  const title = t('switcher.title');
  return (
    <Region id="switcher" index="02" title={title} as="nav" className="sw-region--switcher">
      <EmptyState id="switcher" icon={<ChangesIcon />} title={t('switcher.empty')} hint={t('switcher.hint')} region={title} />
    </Region>
  );
}
