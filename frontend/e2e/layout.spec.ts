import AxeBuilder from '@axe-core/playwright';
import { test, expect, signIn, lazyModuleMatcher, waitForContentReady } from './support/fixtures';
import { MOCK } from './support/mock';

// Spec 007 NFR-01, NFR-06: no screen scrolls sideways at desktop or phone width.
const PATHS = ['/overview', '/groupdashboard', '/groupdashboard?lens=power', '/devicedashboard', '/devicelist', `/devicepage/${MOCK.atticSocket.id}`, '/viewer', `/editor/${MOCK.presenceAutomation.id}`, '/creator', '/assistant', '/settings', '/consoleviewer', '/panel'];

// Spec 059 AC-16 / spec 117: every registered settings section fits without a horizontal scroll.
const SETTINGS_SECTIONS = [
  'appearance', 'cleanup', 'general', 'device-defaults', 'groups', 'esphome', 'zigbee-network', 'firmware',
  'system', 'storage', 'logger', 'energy', 'mcp', 'assistant', 'notifications',
];

test.describe('responsive layout', () => {
  test('no horizontal overflow on any main screen', { tag: '@responsive' }, async ({ page }) => {
    // Broad main-screen sweep: keep it on the PR lane with an explicit budget instead of a nightly variant.
    test.setTimeout(120_000);
    await signIn(page);
    for (const path of [...PATHS, ...SETTINGS_SECTIONS.map((id) => `/settings?section=${id}`)]) {
      await page.goto(path);
      await waitForContentReady(page);
      const overflow = await page.evaluate(() => {
        const scrollers = [document.documentElement, ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main, .hp-content'))];
        return scrollers.map((el) => el.scrollWidth - el.clientWidth).filter((d) => d > 1);
      });
      expect(overflow, `horizontal overflow on ${path}`).toEqual([]);
    }
  });
});

test('mobile hamburger keeps all destinations without a bottom bar or reserved strip', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await signIn(page, '/groupdashboard');
  const menu = page.getByRole('button', { name: 'Open navigation', exact: true });
  const nav = page.getByRole('navigation', { name: 'Main', includeHidden: true });
  const content = page.locator('.nh-content');
  await expect(menu).toBeVisible();
  expect(await content.evaluate((el) => parseFloat(getComputedStyle(el).paddingBottom))).toBeLessThanOrEqual(32);
  await expect(page.getByRole('navigation', { name: 'Primary', includeHidden: true })).toHaveCount(0);
  const destinations = [
    ['Home', '/groupdashboard'], ['Integrations', '/integrations'], ['Automations', '/viewer'],
    ['Assistant', '/assistant'], ['Settings', '/settings'],
  ];
  for (const width of [320, 390, 768]) {
    await page.setViewportSize({ width, height: 844 });
    const menuBox = (await menu.boundingBox())!;
    expect(menuBox.width).toBeGreaterThanOrEqual(44);
    expect(menuBox.height).toBeGreaterThanOrEqual(44);
    await menu.focus();
    await menu.press('Enter');
    await expect(menu).toHaveAttribute('aria-expanded', 'true');
    for (const label of ['Home', 'Integrations', 'Automations', 'Assistant', 'Settings']) {
      await expect(nav.getByRole('link', { name: label, exact: true })).toBeVisible();
    }
    await expect(nav.getByRole('link', { name: 'Device list', exact: true })).toHaveCount(0);
    await expect(nav.getByRole('button', { name: 'Permit join', exact: true })).toBeVisible();
    await expect(nav.getByRole('button', { name: 'Sign out', exact: true })).toBeVisible();
    await menu.press('Escape');
    await expect(nav).not.toBeVisible();
    if (width !== 390) continue;
    for (const [label, path] of destinations) {
      await menu.click();
      const link = nav.getByRole('link', { name: label, exact: true });
      const box = (await link.boundingBox())!;
      expect(box.width).toBeGreaterThanOrEqual(44);
      expect(box.height).toBeGreaterThanOrEqual(44);
      await link.click();
      await expect(page).toHaveURL(new RegExp(`${path}$`));
      await expect(menu).toHaveAttribute('aria-expanded', 'false');
      await menu.click();
      await expect(nav.getByRole('link', { name: label, exact: true })).toHaveAttribute('aria-current', 'page');
      await menu.press('Escape');
    }
  }
  await page.goto('/creator');
  await menu.click();
  await expect(nav.getByRole('link', { name: 'Automations', exact: true })).toHaveAttribute('aria-current', 'page');
  await page.evaluate(() => document.documentElement.style.setProperty('--nh-safe-bottom', '32px'));
  expect(await nav.evaluate((el) => parseFloat(getComputedStyle(el).paddingBottom))).toBeGreaterThanOrEqual(32);
  await menu.press('Escape');
  await page.setViewportSize({ width: 390, height: 844 });
  expect(await content.evaluate((el) => parseFloat(getComputedStyle(el).paddingBottom))).toBe(32);
  expect(await page.locator('meta[name="viewport"]').getAttribute('content')).toContain('viewport-fit=cover');
  const manifest = await (await page.request.get('/manifest.webmanifest')).json();
  expect(manifest).toMatchObject({ name: 'NodeHerder' });
  expect(manifest.icons).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ src: '/icons/icon-192.png', sizes: '192x192', type: 'image/png' }),
      expect.objectContaining({ src: '/icons/icon-512.png', sizes: '512x512', type: 'image/png' }),
      expect.objectContaining({ src: '/icons/icon-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' }),
      expect.objectContaining({ src: '/nodeherder.svg', type: 'image/svg+xml' }),
    ])
  );
  await page.route('**/manifest.webmanifest', (route) => route.fulfill({ status: 404 }));
  await page.reload();
  await expect(menu).toBeVisible();
  await menu.click();
  await expect(nav).toBeVisible();
  await menu.press('Escape');
  await page.setViewportSize({ width: 1280, height: 844 });
  await expect(nav).toBeVisible();
  await expect(menu).not.toBeVisible();
});

test('main routes have no serious or critical automated accessibility violations', async ({ page }) => {
  // FEUI-08: desktop only (the mobile project filters to @responsive/@smoke).
  test.setTimeout(120_000);
  await signIn(page);
  const routes = [
    ...PATHS,
    ...SETTINGS_SECTIONS.map((id) => `/settings?section=${id}`),
  ];
  const findings: Record<string, Array<{ id: string; impact?: string | null; targets: unknown[] }>> = {};
  for (const path of routes) {
    await page.goto(path);
    await waitForContentReady(page);
    const results = await new AxeBuilder({ page }).analyze();
    const serious = results.violations
      .filter((violation) => violation.impact === 'serious' || violation.impact === 'critical')
      .map((violation) => ({
        id: violation.id,
        impact: violation.impact,
        targets: violation.nodes.map((node) => node.target),
        summaries: violation.nodes.map((node) => node.failureSummary),
      }));
    if (serious.length) findings[path] = serious;
  }
  expect(findings, 'axe serious/critical violations by route').toEqual({});
});

test('browser theme colour follows the active appearance on toggle and reload', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  await expect(page.getByRole('button', { name: /Switch to (light|dark) mode/ })).toBeVisible();
  const meta = page.locator('meta[name="theme-color"]');
  for (const mode of ['light', 'dark']) {
    await expect(page.getByRole('button', { name: /Switch to (light|dark) mode/ })).toBeVisible();
    const toggle = page.getByRole('button', { name: `Switch to ${mode} mode` });
    if (await toggle.count()) await toggle.click();
    await expect(page.locator('html')).toHaveAttribute('data-mode', mode);
    const background = await page.evaluate(() => getComputedStyle(document.documentElement).getPropertyValue('--nh-bg').trim());
    await expect(meta).toHaveAttribute('content', background);
    let release!: () => void;
    const gate = new Promise<void>((resolve) => { release = resolve; });
    await page.route(lazyModuleMatcher('shell/AppShell'), async (route) => {
      await gate;
      await route.continue();
    });
    try {
      // Appearance is ready before the lazy shell; exercise that ordering on every reload.
      await page.reload({ waitUntil: 'domcontentloaded' });
      await expect(page.getByRole('status').filter({ hasText: 'Loading NodeHerder…' })).toBeVisible();
      await expect(meta).toHaveAttribute('content', background);
    } finally {
      release();
    }
  }
});
