// Browser check for the dashboard-shell capability (OpenSpec change
// add-web-ui-shell). One test per scenario the browser can show, titled
// "dashboard-shell › <scenario>" as in
// openspec/changes/add-web-ui-shell/specs/dashboard-shell/spec.md; each
// WHEN/THEN is a step with a full-page screenshot.
//
// Not in e2e:
// - "Lint for literal colours": a build-time CSS lint, nothing to load in a
//   browser. Covered by web/scripts/lint.test.mjs (vitest) and
//   `pnpm --dir web lint` (task 2.3).
// - "Header present": the exact CSP string is asserted by the Go tests
//   TestCSPConstant and TestHandlerServesFilesWithHeaders in
//   internal/web/web_test.go and TestDashboardRoute in internal/api/api_test.go
//   (task 4.2). "No CSP violations" below also checks the document header as
//   its precondition, so that test cannot pass with the policy missing.
import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import type { Locator, Page } from '@playwright/test';
import { NAME } from '../../src/brand';
import { expect, settle, test } from '../support/fixtures';

const CSP = "default-src 'self'; script-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'";
const THEME_KEY = `${NAME}.theme`;

// Token values from web/tokens/tokens.json (light, and both dark blocks).
const LIGHT = { bg: '#FAFAFA', bgRgb: 'rgb(250, 250, 250)', text: '#111318' };
const DARK = { bg: '#0F1115', bgRgb: 'rgb(15, 17, 21)', text: '#ECEEF2' };

const en = JSON.parse(readFileSync(fileURLToPath(new URL('../../src/i18n/en.json', import.meta.url)), 'utf8')) as Record<string, string>;
const msg = (k: string): string => {
  const v = en[k];
  if (v === undefined) throw new Error(`missing i18n key ${k}`);
  return v;
};

// FR-80 regions in reading order: id, landmark role, i18n prefix. The agent
// detail is not a region: it is a drawer the crew canvas opens on demand
// (agent-detail-drawer, ADR-080), so it is absent from an empty session.
const REGIONS = [
  { id: 'inbox', role: 'region', key: 'inbox' },
  { id: 'switcher', role: 'navigation', key: 'switcher' },
  { id: 'board', role: 'region', key: 'board' },
  { id: 'pipeline', role: 'region', key: 'pipeline' },
  { id: 'crew', role: 'region', key: 'crew' },
  { id: 'stream', role: 'region', key: 'stream' },
] as const;

const word = (theme: 'light' | 'dark') => msg(theme === 'dark' ? 'theme.dark' : 'theme.light');
const toggleName = (theme: 'light' | 'dark') => `${msg('theme.label')}: ${word(theme)}`;
const toggle = (page: Page) => page.getByRole('button', { name: new RegExp(`^${msg('theme.label')}:`) });

async function tokens(page: Page) {
  return page.evaluate(() => {
    const root = getComputedStyle(document.documentElement);
    return {
      bg: root.getPropertyValue('--bg').trim().toUpperCase(),
      text: root.getPropertyValue('--text').trim().toUpperCase(),
      bodyBg: getComputedStyle(document.body).backgroundColor,
      dataTheme: document.documentElement.getAttribute('data-theme'),
      prefersDark: matchMedia('(prefers-color-scheme: dark)').matches,
    };
  });
}

async function storedTheme(page: Page) {
  return page.evaluate((k) => localStorage.getItem(k), THEME_KEY);
}

/** Focus state of the element under keyboard focus. */
async function focusState(page: Page) {
  return page.evaluate(() => {
    const el = document.activeElement as HTMLElement | null;
    if (!el || el === document.body) return null;
    const cs = getComputedStyle(el);
    const r = el.getBoundingClientRect();
    return {
      name: el.getAttribute('aria-label') ?? el.textContent?.replace(/\s+/g, ' ').trim() ?? '',
      region: el.closest('[data-region]')?.getAttribute('data-region') ?? null,
      focusVisible: el.matches(':focus-visible'),
      outlineStyle: cs.outlineStyle,
      outlineWidth: parseFloat(cs.outlineWidth),
      outlineColor: cs.outlineColor,
      top: r.top + window.scrollY,
      inViewport: r.bottom > 0 && r.top < window.innerHeight,
    };
  });
}

function expectVisibleIndicator(s: Awaited<ReturnType<typeof focusState>>, what: string) {
  expect(s, `${what} has focus`).not.toBeNull();
  expect.soft(s!.focusVisible, `${what} matches :focus-visible`).toBe(true);
  expect.soft(s!.outlineStyle, `${what} outline style`).not.toBe('none');
  expect.soft(s!.outlineWidth, `${what} outline width`).toBeGreaterThanOrEqual(2);
  expect.soft(s!.inViewport, `${what} scrolled into view`).toBe(true);
}

async function openShell(page: Page) {
  const res = await page.goto('/');
  expect(res?.status(), 'GET / status').toBe(200);
  await expect(page.getByRole('heading', { level: 1, name: msg('app.title') })).toBeVisible();
  await settle(page);
  return res!;
}

/** Tab past the connection indicator (add-ui-live-state) and the two language buttons (add-ui-i18n) to the theme toggle, checking each stop. */
async function tabToThemeToggle(page: Page) {
  await page.keyboard.press('Tab');
  await expect(page.getByTestId('connection-indicator')).toBeFocused();
  for (const code of ['EN', 'ID']) {
    await page.keyboard.press('Tab');
    await expect(page.getByRole('button', { name: new RegExp(`^${code}:`) })).toBeFocused();
  }
  await page.keyboard.press('Tab');
}

/**
 * WCAG 1.4.3 contrast of every text node on the crew canvas against each
 * colour of its background (background-color and every gradient stop).
 */
async function canvasContrast(page: Page) {
  return page.evaluate(() => {
    const parse = (c: string): [number, number, number, number] | null => {
      const m = c.match(/rgba?\(([^)]+)\)/);
      if (!m) return null;
      const p = m[1]!.split(/[ ,/]+/).filter(Boolean).map(Number);
      return [p[0]!, p[1]!, p[2]!, p[3] ?? 1];
    };
    const lum = ([r, g, b]: number[]) => {
      const f = (v: number) => {
        const s = v / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      };
      return 0.2126 * f(r!) + 0.7152 * f(g!) + 0.0722 * f(b!);
    };
    const ratio = (a: number[], b: number[]) => {
      const [x, y] = [lum(a), lum(b)].sort((m, n) => n - m) as [number, number];
      return (x + 0.05) / (y + 0.05);
    };
    const canvas = document.querySelector<HTMLElement>('.sw-canvas');
    if (!canvas) return [];
    const cs = getComputedStyle(canvas);
    const base = parse(cs.backgroundColor)!;
    const stops = [base, ...[...cs.backgroundImage.matchAll(/rgba?\([^)]+\)/g)].map((m) => parse(m[0])!)]
      // a transparent stop shows the background colour underneath
      .map((c) => (c[3] === 0 ? base : c));
    const rows: { text: string; fg: string; stops: string[]; worst: number; need: number }[] = [];
    const walker = document.createTreeWalker(canvas, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const el = n.parentElement;
      if (!el || !n.textContent?.trim() || el.closest('[hidden]')) continue;
      const ecs = getComputedStyle(el);
      if (ecs.visibility === 'hidden' || ecs.display === 'none') continue;
      // Skip text that sits on its own opaque background inside the canvas.
      let own = false;
      for (let a: HTMLElement | null = el; a && a !== canvas; a = a.parentElement) {
        const bg = parse(getComputedStyle(a).backgroundColor);
        if (bg && bg[3] > 0) own = true;
      }
      if (own) continue;
      const fg = parse(ecs.color)!;
      const size = parseFloat(ecs.fontSize);
      const large = size >= 24 || (size >= 18.66 && Number(ecs.fontWeight) >= 700);
      rows.push({
        text: n.textContent.trim(),
        fg: ecs.color,
        stops: stops.map((s) => `rgb(${s.slice(0, 3).join(', ')})`),
        worst: Math.round(Math.min(...stops.map((s) => ratio(fg, s))) * 100) / 100,
        need: large ? 3 : 4.5,
      });
    }
    return rows;
  });
}

async function regionsPresent(page: Page) {
  for (const r of REGIONS) {
    const title = msg(`${r.key}.title`);
    const region: Locator = page.getByRole(r.role, { name: title, exact: true });
    await expect(region, `${title} landmark`).toBeVisible();
    await expect(region.getByRole('heading', { level: 2, name: title, exact: true })).toBeVisible();
    await expect(region.getByText(msg(`${r.key}.empty`), { exact: true })).toBeVisible();
    await expect(region.getByRole('button', { name: `${msg('empty.more')}: ${title}`, exact: true })).toBeVisible();
  }
  await expect(page.locator('[data-region]')).toHaveCount(REGIONS.length);
}

test('dashboard-shell › Offline load', { tag: ['@G6', '@NFR-10'] }, async ({ page, step, scanView, blocked, requests, baseURL }) => {
  await step('WHEN the dashboard is opened with the machine disconnected from the internet', async () => {
    // Disconnection is simulated by the request guard: every request to a
    // non-loopback host is aborted (and logged) before it leaves the browser.
    await openShell(page);
    await page.waitForLoadState('networkidle');
  });

  await step('THEN the page renders fully', async () => {
    await regionsPresent(page);
    await expect(toggle(page)).toBeVisible();
    const loaded = await page.evaluate(async () => {
      await document.fonts.ready;
      const faces = [...document.fonts].filter((f) => f.status === 'loaded').map((f) => f.family.replace(/["']/g, ''));
      const marks = [...document.querySelectorAll<HTMLImageElement>('img.sw-brand__mark')].map((i) => ({ complete: i.complete, w: i.naturalWidth }));
      return { faces, marks, bodyFont: getComputedStyle(document.body).fontFamily };
    });
    expect(loaded.faces, 'self-hosted Inter loaded').toContain('Inter');
    expect(loaded.bodyFont).toMatch(/^"?Inter"?/);
    expect(loaded.marks.length, 'logo marks').toBe(2);
    for (const m of loaded.marks) expect(m.complete && m.w > 0, 'logo mark loaded').toBe(true);
  });

  await step('THEN the browser records no request to a non-loopback origin', async () => {
    expect(blocked, 'blocked non-loopback requests').toEqual([]);
    expect(requests.length, 'requests recorded').toBeGreaterThan(0);
    const origin = new URL(baseURL!).origin;
    const foreign = requests.filter((u) => !u.startsWith('data:') && new URL(u).origin !== origin);
    expect(foreign, 'requests to any origin other than the server').toEqual([]);
  });

  await step('axe: empty shell', () => scanView('empty shell'));
});

test('dashboard-shell › Empty session', { tag: ['@FR-80'] }, async ({ page, step, scanView }) => {
  await step('WHEN the dashboard loads with no session data', async () => {
    // Global setup starts the server on a new, empty scratch store.
    await openShell(page);
  });

  await step('THEN each region is present with a labelled empty state, and no agent detail region or empty state is present', async () => {
    await regionsPresent(page);
    // agent-detail-drawer (FR-35, FR-80): no detail region, landmark, drawer, or "No agent selected" empty state.
    await expect(page.locator('[data-region="detail"]')).toHaveCount(0);
    await expect(page.getByRole('complementary')).toHaveCount(0);
    await expect(page.getByTestId('agent-detail')).toHaveCount(0);
    await expect(page.locator('[data-empty="detail"]')).toHaveCount(0);
    await expect(page.getByText('No agent selected', { exact: true })).toHaveCount(0);
  });

  await step('axe: empty shell', () => scanView('empty shell'));
});

test('dashboard-shell › System dark mode', { tag: ['@FR-81'] }, async ({ page, step, scanView }) => {
  await step('WHEN the OS prefers dark and no override is set', async () => {
    await page.emulateMedia({ colorScheme: 'dark' });
    await openShell(page);
    expect(await storedTheme(page), 'no saved override').toBeNull();
    const t = await tokens(page);
    expect(t.dataTheme, 'no data-theme override').toBeNull();
    expect(t.prefersDark).toBe(true);
  });

  await step('THEN the page renders with dark tokens', async () => {
    const t = await tokens(page);
    expect(t.bg).toBe(DARK.bg);
    expect(t.text).toBe(DARK.text);
    expect(t.bodyBg).toBe(DARK.bgRgb);
    await expect(toggle(page)).toHaveAccessibleName(toggleName('dark'));
    await expect(page.locator('img.sw-brand__mark--dark')).toBeVisible();
    await expect(page.locator('img.sw-brand__mark--light')).toBeHidden();
  });

  await step('axe: system dark', () => scanView('system dark'));
});

test('dashboard-shell › Manual override persists', { tag: ['@FR-81'] }, async ({ page, step, scanView }) => {
  await step('WHEN the user selects light while the OS prefers dark and reloads the page', async () => {
    await page.emulateMedia({ colorScheme: 'dark' });
    await openShell(page);
    await expect(toggle(page)).toHaveAccessibleName(toggleName('dark'));
    await step('the user selects light', async () => {
      await toggle(page).click();
      await expect(toggle(page)).toHaveAccessibleName(toggleName('light'));
      await settle(page);
    });
    await step('the user reloads the page', async () => {
      await page.reload();
      await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
      await settle(page);
    });
  });

  await step('THEN the page renders with light tokens', async () => {
    const t = await tokens(page);
    expect(t.prefersDark, 'OS still prefers dark').toBe(true);
    expect(t.dataTheme).toBe('light');
    expect(t.bg).toBe(LIGHT.bg);
    expect(t.text).toBe(LIGHT.text);
    expect(t.bodyBg).toBe(LIGHT.bgRgb);
    expect(await storedTheme(page)).toBe('light');
    await expect(toggle(page)).toHaveAccessibleName(toggleName('light'));
    await expect(page.locator('img.sw-brand__mark--light')).toBeVisible();
    await expect(page.locator('img.sw-brand__mark--dark')).toBeHidden();
  });

  await step('axe: light override under dark OS', () => scanView('light override, OS dark'));
});

test('dashboard-shell › No CSP violations', { tag: ['@SEC-08'] }, async ({ page, step, scanView }) => {
  const consoleLines: string[] = [];
  const pageErrors: string[] = [];
  page.on('console', (m) => consoleLines.push(`${m.type()}: ${m.text()}`));
  page.on('pageerror', (e) => pageErrors.push(String(e)));
  // Init scripts run through the debugging protocol, outside the page's CSP.
  await page.addInitScript(() => {
    const w = window as unknown as { __swCsp: string[] };
    w.__swCsp = [];
    document.addEventListener('securitypolicyviolation', (e) => w.__swCsp.push(`${e.violatedDirective} ${e.blockedURI}`));
  });
  const violations = () => page.evaluate(() => (window as unknown as { __swCsp: string[] }).__swCsp);
  const cspConsole = () => consoleLines.filter((l) => /content security policy|content-security-policy/i.test(l));

  let header: string | undefined;
  await step('WHEN the page loads in a browser', async () => {
    const res = await openShell(page);
    await page.waitForLoadState('networkidle');
    header = (await res.allHeaders())['content-security-policy'];
  });

  await step('THEN the console reports no CSP violations', async () => {
    expect(header, 'precondition: the document carries the SEC-08 policy').toBe(CSP);
    expect(cspConsole(), 'CSP console messages').toEqual([]);
    expect(await violations(), 'securitypolicyviolation events').toEqual([]);
    expect(consoleLines.filter((l) => l.startsWith('error')), 'console errors').toEqual([]);
    expect(pageErrors, 'uncaught page errors').toEqual([]);
  });

  await step('axe: empty shell', () => scanView('empty shell'));

  await step('control: a planted inline script is reported as a violation', async () => {
    await page.evaluate(() => {
      const s = document.createElement('script');
      s.textContent = 'window.__swPlanted = true';
      document.body.append(s);
    });
    await expect.poll(violations).toHaveLength(1);
    expect(await page.evaluate(() => (window as unknown as { __swPlanted?: boolean }).__swPlanted)).toBeUndefined();
    await expect.poll(() => cspConsole().length).toBeGreaterThan(0);
  });
});

test('dashboard-shell › Axe scan', { tag: ['@FR-84', '@NFR-09'] }, async ({ page, step, scanView }) => {
  // Both dark blocks in tokens.css are covered: the system one
  // (prefers-color-scheme) and the override one (data-theme="dark").
  const views = [
    { label: 'light theme (system)', os: 'light', override: null },
    { label: 'dark theme (system)', os: 'dark', override: null },
    { label: 'dark theme (override, OS light)', os: 'light', override: 'dark' },
    { label: 'light theme (override, OS dark)', os: 'dark', override: 'light' },
  ] as const;
  const found: Record<string, Awaited<ReturnType<typeof scanView>>> = {};
  const gradient: Record<string, Awaited<ReturnType<typeof canvasContrast>>> = {};

  await step('WHEN axe runs against the empty shell in light and dark themes', async () => {
    for (const v of views) {
      await step(`axe: ${v.label}`, async () => {
        await page.emulateMedia({ colorScheme: v.os });
        await page.goto('/');
        await page.evaluate(([k, o]) => (o ? localStorage.setItem(k, o) : localStorage.removeItem(k)), [THEME_KEY, v.override] as const);
        await openShell(page);
        const t = await tokens(page);
        const dark = (v.override ?? v.os) === 'dark';
        expect(t.bg, `${v.label} tokens`).toBe(dark ? DARK.bg : LIGHT.bg);
        found[v.label] = await scanView(v.label);
        gradient[v.label] = await canvasContrast(page);
      });
    }
  });

  await step('THEN it reports no serious or critical issues', async () => {
    expect(Object.keys(found)).toHaveLength(views.length);
    for (const [label, all] of Object.entries(found)) {
      expect(all.filter((x) => x.impact === 'serious' || x.impact === 'critical'), label).toEqual([]);
    }
    // axe returns color-contrast "incomplete" for text on the crew canvas dot
    // field (background gradient), so WCAG 1.4.3 is measured here against
    // every colour of that background, worst case.
    await test.info().attach('crew canvas contrast', { body: JSON.stringify(gradient, null, 2), contentType: 'application/json' });
    for (const [label, rows] of Object.entries(gradient)) {
      expect(rows.length, `${label}: text nodes on the canvas`).toBeGreaterThan(0);
      for (const r of rows) {
        expect.soft(r.worst, `${label}: "${r.text}" ${r.fg} on ${r.stops.join(' / ')} (needs ${r.need}:1)`).toBeGreaterThanOrEqual(r.need);
      }
    }
  });
});

test('dashboard-shell › Keyboard-only operation', { tag: ['@FR-84', '@NFR-09'] }, async ({ page, step, scanView }) => {
  let initial: 'light' | 'dark' = 'light';

  await step('WHEN a keyboard-only user presses Tab from the top of the page', async () => {
    await openShell(page);
    initial = (await tokens(page)).prefersDark ? 'dark' : 'light';
    expect(await page.evaluate(() => document.activeElement === document.body), 'focus starts at the top').toBe(true);
    await tabToThemeToggle(page);
  });

  await step('THEN focus reaches the theme toggle and every region\'s empty-state control in reading order with a visible indicator, and Enter or Space toggles the theme', async () => {
    const other = initial === 'dark' ? 'light' : 'dark';

    await step('focus is on the theme toggle with a visible indicator', async () => {
      await expect(toggle(page)).toBeFocused();
      expectVisibleIndicator(await focusState(page), 'theme toggle');
    });

    await step('Enter toggles the theme', async () => {
      await page.keyboard.press('Enter');
      await expect(toggle(page)).toHaveAccessibleName(toggleName(other));
      expect((await tokens(page)).dataTheme).toBe(other);
      await expect(toggle(page)).toBeFocused();
      await settle(page);
    });

    await step('Space toggles the theme', async () => {
      await page.keyboard.press('Space');
      await expect(toggle(page)).toHaveAccessibleName(toggleName(initial));
      expect((await tokens(page)).dataTheme).toBe(initial);
      await settle(page);
    });

    // The header's view toggle (add-change-board) follows the theme toggle.
    await step('Tab reaches the view toggle', async () => {
      await page.keyboard.press('Tab');
      await expect(page.getByTestId('view-toggle')).toBeFocused();
      expectVisibleIndicator(await focusState(page), 'view toggle');
    });

    const order: string[] = [];
    let lastTop = -Infinity;
    const singleColumn = (page.viewportSize()?.width ?? 1280) <= 860;
    for (const r of REGIONS) {
      const title = msg(`${r.key}.title`);
      await step(`Tab reaches the ${title} empty-state control`, async () => {
        await page.keyboard.press('Tab');
        const s = await focusState(page);
        expectVisibleIndicator(s, `${title} control`);
        expect(s!.name).toBe(`${msg('empty.more')}: ${title}`);
        order.push(s!.region ?? '?');
        // In the single-column layout reading order is also top-to-bottom.
        if (singleColumn) expect.soft(s!.top, `${title} is below the previous control`).toBeGreaterThan(lastTop);
        lastTop = s!.top;
      });
    }
    expect(order, 'reading order').toEqual(REGIONS.map((r) => r.id));

    await step('Tab after the last control leaves the shell', async () => {
      await page.keyboard.press('Tab');
      expect(await focusState(page), 'no further focus stop in the page').toBeNull();
    });
  });

  await step('axe: after keyboard use', () => scanView('after keyboard use'));
});

test('dashboard-shell › Reduced motion preference', { tag: ['@NFR-09', '@FR-43'] }, async ({ page, step, scanView }) => {
  const durations = () =>
    page.evaluate(() => {
      const nonZero = (v: string) => v.split(',').some((d) => parseFloat(d) !== 0);
      const offenders: string[] = [];
      let checked = 0;
      const els = [document.documentElement, ...document.querySelectorAll<HTMLElement>('body, body *')];
      for (const el of els) {
        for (const pseudo of [null, '::before', '::after'] as const) {
          const cs = getComputedStyle(el, pseudo);
          if (pseudo && cs.content === 'none') continue;
          checked += 1;
          for (const p of ['transition-duration', 'transition-delay', 'animation-duration', 'animation-delay'] as const) {
            const v = cs.getPropertyValue(p);
            if (nonZero(v)) offenders.push(`${el.tagName.toLowerCase()}.${el.className}${pseudo ?? ''} ${p}=${v}`);
          }
        }
      }
      return { checked, offenders };
    });
  const btnTransition = () => toggle(page).evaluate((el) => getComputedStyle(el).transitionDuration);

  await step('control: without the preference the toggle has a transition', async () => {
    await page.emulateMedia({ reducedMotion: 'no-preference' });
    await openShell(page);
    expect(parseFloat(await btnTransition()), 'toggle transition-duration without reduce').toBeGreaterThan(0);
  });

  await step('WHEN the browser reports prefers-reduced-motion: reduce', async () => {
    await page.emulateMedia({ reducedMotion: 'reduce' });
    expect(await page.evaluate(() => matchMedia('(prefers-reduced-motion: reduce)').matches)).toBe(true);
    await settle(page);
  });

  await step('THEN computed transition and animation durations on shell elements are zero', async () => {
    const d = await durations();
    expect(d.checked, 'elements checked').toBeGreaterThan(30);
    expect(d.offenders).toEqual([]);
    expect(parseFloat(await btnTransition())).toBe(0);
    // A theme switch and an opened hint start no transition or animation.
    await toggle(page).click();
    await page.getByRole('button', { name: `${msg('empty.more')}: ${msg('inbox.title')}` }).click();
    expect(await page.evaluate(() => document.getAnimations().length), 'running animations after interaction').toBe(0);
    expect((await durations()).offenders).toEqual([]);
  });

  await step('axe: reduced motion', () => scanView('reduced motion, after toggle and hint'));
});

test('dashboard-shell › Toggle announces state', { tag: ['@FR-85'] }, async ({ page, step, scanView }) => {
  let theme: 'light' | 'dark' = 'light';

  await step('WHEN a screen reader focuses the theme toggle', async () => {
    await openShell(page);
    theme = (await tokens(page)).prefersDark ? 'dark' : 'light';
    await tabToThemeToggle(page);
    await expect(toggle(page)).toBeFocused();
  });

  await step('THEN it announces the control name and the current theme as a word (light or dark)', async () => {
    const focused = page.locator(':focus');
    await expect(focused).toHaveAccessibleName(toggleName(theme));
    await expect(focused).toMatchAriaSnapshot(`- 'button "${toggleName(theme)}"'`);
    // The word is on screen too, not carried by colour or icon alone.
    await expect(focused.locator('.sw-theme__value')).toHaveText(word(theme));
    await expect(focused.locator('.sw-theme__value')).toBeVisible();

    await step('after a switch it announces the new word', async () => {
      const other = theme === 'dark' ? 'light' : 'dark';
      await page.keyboard.press('Enter');
      await expect(focused).toHaveAccessibleName(toggleName(other));
      await expect(focused).toMatchAriaSnapshot(`- 'button "${toggleName(other)}"'`);
      await settle(page);
    });
  });

  await step('axe: toggle focused', () => scanView('toggle focused'));
});
