import markDark from '@logo/specwave-mark-dark.svg';
import mark from '@logo/specwave-mark.svg';
import { t } from '../i18n';
import { ConnectionIndicator } from './ConnectionIndicator';
import { LanguageSwitcher } from './LanguageSwitcher';
import { ThemeToggle } from './ThemeToggle';
import { ViewToggle } from './ViewToggle';

/**
 * Top bar. The mark is used unchanged from assets/logo (docs/LOGO.md): the
 * light-ground file, or the dark-ground file in dark theme. The name sits
 * beside it as text, so the mark alone is decorative.
 */
export function Header() {
  return (
    <header class="sw-top">
      <div class="sw-brand">
        <img class="sw-brand__mark sw-brand__mark--light" src={mark} alt="" width="32" height="32" />
        <img class="sw-brand__mark sw-brand__mark--dark" src={markDark} alt="" width="32" height="32" />
        <h1 class="sw-brand__name">{t('app.title')}</h1>
        <span class="sw-brand__tag">{t('app.tagline')}</span>
      </div>
      <div class="sw-top__actions">
        <ConnectionIndicator />
        <LanguageSwitcher />
        <ThemeToggle />
        <ViewToggle />
      </div>
    </header>
  );
}
