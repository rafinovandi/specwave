import { t } from '../i18n';
import { EmptyState } from './EmptyState';
import { PipelineIcon } from './icons';
import { Region } from './Region';

/** Stage pipeline (FR-80): stages of the selected change. Empty until live state arrives (change add-ui-live-state). */
export function StagePipeline() {
  const title = t('pipeline.title');
  return (
    <Region id="pipeline" index="04" title={title} className="sw-region--pipeline">
      <EmptyState id="pipeline" icon={<PipelineIcon />} title={t('pipeline.empty')} hint={t('pipeline.hint')} region={title} variant="inline" />
    </Region>
  );
}
