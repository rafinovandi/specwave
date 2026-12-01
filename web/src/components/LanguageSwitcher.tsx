import { useState } from 'preact/hooks';
import { chooseLang, LANGS, t, useLang, type Lang } from '../i18n';
import { CheckIcon, GlobeIcon } from './icons';

/**
 * Language switch (FR-82). Two native buttons in a labelled group; the active
 * one has aria-pressed and a check icon, not colour alone. Choosing a language
 * changes every label at once without a reload and leaves the stream and the
 * selection alone; focus stays on the pressed button, and a polite live region
 * announces the change in the new language (FR-84, NFR-09).
 */
export function LanguageSwitcher() {
  const active = useLang();
  const [announcement, setAnnouncement] = useState('');

  const choose = (next: Lang) => {
    if (next === active) return;
    chooseLang(next);
    setAnnouncement(t('lang.announce', { language: t(`lang.name.${next}`) }));
  };

  return (
    <div class="sw-lang" role="group" aria-label={t('lang.label')}>
      <GlobeIcon />
      {LANGS.map((l) => (
        <button
          type="button"
          key={l}
          class="sw-btn sw-lang__opt"
          lang={l}
          aria-pressed={l === active ? 'true' : 'false'}
          aria-label={`${t(`lang.code.${l}`)}: ${t(`lang.name.${l}`)}`}
          onClick={() => choose(l)}
        >
          {l === active ? <CheckIcon /> : null}
          <span>{t(`lang.code.${l}`)}</span>
        </button>
      ))}
      <span class="sw-vh" role="status" aria-live="polite">
        {announcement}
      </span>
    </div>
  );
}
