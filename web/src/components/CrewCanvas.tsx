import { t } from '../i18n';
import { EmptyState } from './EmptyState';
import { AgentIcon, CrewIcon } from './icons';
import { Region } from './Region';

/**
 * Crew canvas with the agent detail panel beside it (FR-80). Plain DOM; the
 * wires SVG and agent cards arrive with the crew canvas change.
 */
export function CrewCanvas() {
  const title = t('crew.title');
  const detail = t('detail.title');
  return (
    <div class="sw-crew">
      <Region id="crew" index="05" title={title} className="sw-region--crew">
        <div class="sw-canvas">
          <EmptyState id="crew" icon={<CrewIcon />} title={t('crew.empty')} hint={t('crew.hint')} region={title} />
        </div>
      </Region>
      <Region id="detail" index="06" title={detail} as="aside" className="sw-region--detail">
        <EmptyState id="detail" icon={<AgentIcon />} title={t('detail.empty')} hint={t('detail.hint')} region={detail} />
      </Region>
    </div>
  );
}
