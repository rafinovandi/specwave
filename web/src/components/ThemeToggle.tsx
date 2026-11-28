import { useEffect, useState } from 'preact/hooks';
import { t } from '../i18n';
import { currentTheme, onSystemThemeChange, setTheme, type Theme } from '../theme';
import { MoonIcon, SunIcon } from './icons';

/**
 * Light/dark switch (FR-81). Its accessible name carries the current theme as
 * a word, e.g. "Theme: Dark", never colour alone (FR-85). A click or Enter or
 * Space switches to the other theme and saves the choice.
 */
export function ThemeToggle() {
  const [theme, setState] = useState<Theme>(() => currentTheme());
  // While no override is saved, follow the system setting live.
  useEffect(() => onSystemThemeChange(() => setState(currentTheme())), []);

  const toggle = () => {
    const next: Theme = theme === 'dark' ? 'light' : 'dark';
    setTheme(next);
    setState(next);
  };

  return (
    <button type="button" class="sw-btn sw-theme" data-theme-state={theme} onClick={toggle}>
      {theme === 'dark' ? <MoonIcon /> : <SunIcon />}
      <span class="sw-theme__label">{t('theme.label')}:</span>{' '}
      <span class="sw-theme__value">{t(theme === 'dark' ? 'theme.dark' : 'theme.light')}</span>
    </button>
  );
}
