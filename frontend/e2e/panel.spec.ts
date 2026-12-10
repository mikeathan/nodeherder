import { test, expect, signIn, lazyModuleMatcher, APP_WS_URL } from './support/fixtures';
import { ui } from './support/ui';
import { MOCK } from './support/mock';

// Keep the wall-panel suite deterministic regardless of the runner's local clock; night has
// its own explicit test below.
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    if (!localStorage.getItem('nodeherder_panel_night')) {
      localStorage.setItem('nodeherder_panel_night', JSON.stringify({ mode: 'day', at: Date.now() }));
    }
  });
});

// Spec 007 US-07 (AC-23, AC-24): panel mode shows each Home area and exits back to Home.
test.describe('panel mode', () => {
  test('shows one tab per area and exits to Home', { tag: '@smoke' }, async ({ page }) => {
    await signIn(page, ui.panel.path);
    await expect(ui.panel.roomTabs(page)).toHaveCount(MOCK.groups.length);
    await ui.panel.roomTabs(page).nth(1).click();
    await expect(ui.panel.roomTabs(page).nth(1)).toHaveAttribute('aria-selected', 'true');
    await ui.panel.exit(page).click();
    await expect(page).toHaveURL(/\/groupdashboard$/);
  });
});

test('Panel mode returns to the Home lens that opened it', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices');
  await page.getByRole('link', { name: 'Panel mode', exact: true }).click();
  await expect(page).toHaveURL(/\/panel\?returnTo=/);
  await ui.panel.exit(page).click();
  await expect(page).toHaveURL(/\/groupdashboard\?lens=devices$/);
});

// Spec 011: the Panel view owns this pin-and-return flow.
test.describe('browser default view', () => {
  const pinName = 'Pin view as the default on this browser';
  const unpinName = 'Unpin view as the default on this browser';

  test('pins explicitly, preserves direct links, replaces and clears the default', async ({ page }, testInfo) => {
    await signIn(page, '/panel');
    const pin = page.getByRole('button', { name: pinName });
    await pin.focus();
    await expect(pin).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('button', { name: unpinName })).toHaveAttribute('aria-pressed', 'true');
    const pinned = page.getByRole('button', { name: unpinName });
    await pinned.hover();
    const roomColors = await page.getByRole('button', { name: 'Rooms', exact: true }).evaluate((el) => {
      const style = getComputedStyle(el);
      return { color: style.color, background: style.backgroundColor };
    });
    const pinColors = await pinned.evaluate((el) => {
      const style = getComputedStyle(el);
      return { color: style.color, background: style.backgroundColor, outline: style.boxShadow };
    });
    // Saved preference must not look like a second selected panel page.
    expect(pinColors.background).not.toBe(roomColors.background);
    expect(pinColors.outline).not.toBe('none');
    await expect(page.getByRole('button', { name: 'Rooms', exact: true })).toHaveAttribute('aria-pressed', 'true');
    await page.screenshot({ path: testInfo.outputPath('panel-pinned.png'), fullPage: true, scale: 'css' });
    await page.reload();
    await expect(page.getByRole('button', { name: unpinName })).toBeVisible();
    await page.goto('/');
    await expect(page).toHaveURL(/\/panel$/);

    await ui.panel.exit(page).click();
    await expect(page).toHaveURL(/\/groupdashboard$/);
    await expect(page.getByRole('button', { name: pinName })).toHaveAttribute('aria-pressed', 'false');
    await page.goto('/?redirect=/settings');
    await expect(page).toHaveURL(/\/settings$/);
    await page.goto('/');
    await expect(page).toHaveURL(/\/panel$/);

    await page.goto('/overview');
    await page.getByRole('button', { name: pinName }).click();
    await page.screenshot({ path: testInfo.outputPath('overview-pinned.png'), fullPage: true, scale: 'css' });
    await page.goto('/');
    await expect(page).toHaveURL(/\/groupdashboard\?lens=attention$/);
    await ui.shell.signOut(page);
    await signIn(page);
    await expect(page).toHaveURL(/\/groupdashboard\?lens=attention$/);
    await page.getByRole('button', { name: unpinName }).click();
    await page.goto('/');
    await expect(page).toHaveURL(/\/groupdashboard$/);
    await page.goto(`/devicepage/${MOCK.atticSocket.id}`);
    await expect(page.getByRole('button', { name: pinName })).toHaveCount(0);
    await page.goto('/creator');
    await expect(page.getByRole('button', { name: pinName })).toHaveCount(0);
  });

  test('sign-out waits for a deferred shell before opening navigation', { tag: '@responsive' }, async ({ page }) => {
    await signIn(page, '/overview');
    await expect(page.getByRole('navigation', { name: 'Main', includeHidden: true })).toBeAttached();
    let release!: () => void;
    const gate = new Promise<void>((resolve) => { release = resolve; });
    let gated = false;
    // Vite can append an HMR timestamp; hold the module regardless of its query string.
    await page.route(lazyModuleMatcher('shell/AppShell'), async (route) => {
      gated = true;
      await gate;
      await route.continue();
    });
    try {
      await page.goto('/overview', { waitUntil: 'domcontentloaded' });
      await expect.poll(() => gated).toBe(true);
      await expect(page.getByRole('status').filter({ hasText: 'Loading NodeHerder…' })).toBeVisible();
      const skeleton = page.locator('.shell-loading');
      const box = (await skeleton.boundingBox())!;
      expect(box.width).toBe(page.viewportSize()!.width);
      expect(box.height).toBe(page.viewportSize()!.height);
      expect(await skeleton.evaluate((el) => getComputedStyle(el).backgroundColor)).not.toBe('rgba(0, 0, 0, 0)');
      await expect(skeleton.getByRole('button')).toHaveCount(0);
      const signingOut = ui.shell.signOut(page);
      // Complete an ordered browser read while the module gate is still closed. The old
      // helper's one-shot visibility check skips the phone drawer in this state.
      expect(await page.getByRole('button', { name: 'Open navigation' }).isVisible()).toBe(false);
      release();
      await signingOut;
      await expect(ui.login.signInButton(page)).toBeVisible();
    } finally {
      release();
    }
  });

  test('invalid storage falls back; blocked preference storage still allows navigation', async ({ page }) => {
    await signIn(page);
    await page.evaluate(() => localStorage.setItem('nodeherder_default_view', 'unknown-view'));
    await page.goto('/');
    await expect(page).toHaveURL(/\/groupdashboard$/);
    await page.addInitScript(() => {
      const guard = (key: string) => {
        if (key === 'nodeherder_default_view') throw new Error('Preference storage blocked');
      };
      const getItem = Storage.prototype.getItem;
      Storage.prototype.getItem = function (this: Storage, key: string) {
        guard(key);
        return getItem.call(this, key);
      };
      const setItem = Storage.prototype.setItem;
      Storage.prototype.setItem = function (this: Storage, key: string, value: string) {
        guard(key);
        setItem.call(this, key, value);
      };
      const removeItem = Storage.prototype.removeItem;
      Storage.prototype.removeItem = function (this: Storage, key: string) {
        guard(key);
        removeItem.call(this, key);
      };
    });
    await page.goto('/panel');
    await page.getByRole('button', { name: pinName }).click();
    await expect(page.getByRole('button', { name: unpinName })).toHaveAttribute('aria-pressed', 'true');
    await ui.panel.exit(page).click();
    await expect(page).toHaveURL(/\/groupdashboard$/);
    await page.getByRole('button', { name: pinName, exact: true }).click();
    await expect(page.getByRole('button', { name: unpinName, exact: true })).toHaveAttribute('aria-pressed', 'true');
    await page.getByRole('button', { name: unpinName, exact: true }).click();
    await page.reload();
    await page.goto('/');
    await expect(page).toHaveURL(/\/groupdashboard$/);
  });
});


test('panel dock stays compact with accessible touch targets and keyboard navigation', { tag: '@responsive' }, async ({ page }, testInfo) => {
  await signIn(page, '/panel');
  const dock = page.getByRole('navigation', { name: 'Panel', exact: true });
  const pin = dock.getByRole('button', { name: 'Pin view as the default on this browser' });
  const status = dock.getByRole('button', { name: 'Status', exact: true });
  const rooms = dock.getByRole('button', { name: 'Rooms', exact: true });
  await status.focus(); await status.press('Enter');
  await expect(status).toHaveAttribute('aria-pressed', 'true');
  await expect(rooms).toHaveAttribute('aria-pressed', 'false');
  await rooms.focus(); await rooms.press('Enter');
  await expect(rooms).toHaveAttribute('aria-pressed', 'true');
  const widths = testInfo.project.name === 'mobile' ? [390, 320] : [1280];
  for (const width of widths) {
    await page.setViewportSize({ width, height: 844 });
    const bounds = await dock.boundingBox();
    expect(bounds).not.toBeNull();
    expect(bounds!.height).toBeLessThanOrEqual(60);
    expect(bounds!.x).toBeGreaterThanOrEqual(0);
    expect(bounds!.x + bounds!.width).toBeLessThanOrEqual(width);
    for (const control of await dock.locator('button, a').all()) {
      const box = (await control.boundingBox())!;
      expect(box.width).toBeGreaterThanOrEqual(44);
      expect(box.height).toBeGreaterThanOrEqual(44);
    }
    if (width <= 760) await expect(pin.locator('span')).toBeHidden();
    else await expect(pin.locator('span')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);
    await page.screenshot({ path: testInfo.outputPath(`compact-panel-${width}.png`), fullPage: true, scale: 'css' });
  }
  await pin.press('Enter');
  await expect(dock.getByRole('button', { name: 'Unpin view as the default on this browser' })).toHaveAttribute('aria-pressed', 'true');
  await page.getByRole('button', { name: 'Switch to dark mode', exact: true }).click();
  await page.screenshot({ path: testInfo.outputPath('compact-panel-dark-pinned.png'), fullPage: true, scale: 'css' });
  await dock.getByRole('button', { name: 'Exit panel', exact: true }).click();
  await expect(page).toHaveURL(/\/groupdashboard$/);
});

for (const stored of ['Infinity', '1.5', 'NaN']) {
  test(`invalid saved room ${stored} falls back without breaking the panel`, async ({ page }) => {
    await page.addInitScript((value) => localStorage.setItem('nodeherder_panel_room', value), stored);
    const errors: string[] = [];
    page.on('pageerror', (error) => errors.push(error.message));
    await signIn(page, '/panel');
    const tabs = page.getByRole('tablist', { name: 'Rooms' }).getByRole('tab');
    await expect(tabs.first()).toHaveAttribute('aria-selected', 'true');
    await expect(page.getByRole('navigation', { name: 'Panel', exact: true })).toBeVisible();
    expect(errors).toEqual([]);
  });
}

test('room keyboard focus follows selection and modal controls never change rooms', async ({ page }) => {
  await signIn(page, '/panel');
  const tabs = page.getByRole('tablist', { name: 'Rooms' }).getByRole('tab');
  await tabs.first().focus();
  await tabs.first().press('ArrowRight');
  await expect(tabs.nth(1)).toBeFocused();
  await expect(tabs.nth(1)).toHaveAttribute('aria-selected', 'true');
  await expect(tabs.first()).toHaveAttribute('tabindex', '-1');
  await tabs.nth(1).press('End');
  await expect(tabs.last()).toBeFocused();
  await expect(page.getByRole('tabpanel')).toHaveAttribute('aria-labelledby', await tabs.last().getAttribute('id') as string);
  await tabs.last().press('ArrowRight');
  await expect(tabs.first()).toBeFocused();
  await tabs.first().press('Home');
  await expect(tabs.first()).toHaveAttribute('aria-selected', 'true');
  await page.getByRole('button', { name: 'Appearance', exact: true }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: 'Dark', exact: true }).focus();
  await page.keyboard.press('ArrowRight');
  await expect(tabs.first()).toHaveAttribute('aria-selected', 'true');
  await page.keyboard.press('Escape');
  await page.locator('#nh-content').focus();
  await page.keyboard.press('Control+ArrowRight');
  await expect(tabs.first()).toHaveAttribute('aria-selected', 'true');
  await page.keyboard.press('ArrowRight');
  await expect(tabs.nth(1)).toHaveAttribute('aria-selected', 'true');
});

test('panel disconnect status leaves the dock usable in narrow and short viewports', { tag: '@responsive' }, async ({ page }, testInfo) => {
  let disconnected = false;
  let disconnect: (() => Promise<void>) | undefined;
  await page.routeWebSocket(APP_WS_URL, (socket) => {
    if (disconnected) { void socket.close(); return; }
    socket.connectToServer(); disconnect = () => socket.close();
  });
  await signIn(page, '/panel');
  disconnected = true; await disconnect?.();
  const chip = page.locator('.nh-conn:not([aria-hidden="true"])');
  await expect(chip).toHaveClass(/is-reconnecting/);
  await expect(chip).toHaveClass(/is-attention/);
  for (const viewport of [{ width: 320, height: 844 }, { width: 844, height: 390 }]) {
    await page.setViewportSize(viewport);
    const dock = (await page.getByRole('navigation', { name: 'Panel', exact: true }).boundingBox())!;
    expect(dock.y + dock.height).toBeLessThanOrEqual(viewport.height);
    await page.getByRole('button', { name: 'Status', exact: true }).click();
    await expect(page.getByRole('button', { name: 'Status', exact: true })).toHaveAttribute('aria-pressed', 'true');
    await page.getByRole('button', { name: 'Rooms', exact: true }).click();
  }
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({ path: testInfo.outputPath('panel-notice-clear-of-dock.png'), fullPage: true, scale: 'css' });
  await chip.click();
  await expect(page.getByRole('dialog', { name: 'Connection' })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog', { name: 'Connection' })).toHaveCount(0);
  await expect(chip).toHaveClass(/is-reconnecting/);
  await page.getByRole('navigation', { name: 'Panel', exact: true }).getByRole('button', { name: 'Exit panel', exact: true }).click();
  await expect(page).toHaveURL(/\/groupdashboard$/);
});

test('12-hour clock remains on one line at 320px', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 844 });
  await signIn(page, '/panel');
  await page.locator('.hp-clock b').evaluate((el) => { el.textContent = '12:59 PM'; });
  const size = await page.locator('.hp-clock b').evaluate((el) => {
    const range = document.createRange(); range.selectNodeContents(el);
    return { lines: range.getClientRects().length, width: el.scrollWidth, available: el.clientWidth };
  });
  expect(size.lines).toBe(1);
  expect(size.width).toBeLessThanOrEqual(size.available + 1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth)).toBe(false);
});

// Spec 070: night keeps the clock and at most four controls, and the manual choice survives reload.
test('night mode simplifies the room and persists for the night', async ({ page }) => {
  await signIn(page, '/panel');
  await page.getByRole('button', { name: 'Switch to night mode' }).click();
  await expect(page.getByRole('button', { name: 'Switch to day mode' })).toBeVisible();
  const controls = page.locator('.hp-buttons > .pb');
  await expect.poll(() => controls.count()).toBeGreaterThan(0);
  expect(await controls.count()).toBeLessThanOrEqual(4);
  await page.reload();
  await expect(page.getByRole('button', { name: 'Switch to day mode' })).toBeVisible();
  await page.getByRole('button', { name: 'Switch to day mode' }).click();
  await expect(page.getByRole('button', { name: 'Switch to night mode' })).toBeVisible();
});

// Spec 070: the four night controls are chosen, not implied by room order.
test('night essentials are selectable and persist', async ({ page }) => {
  await signIn(page, '/panel');
  await page.getByRole('button', { name: 'Switch to night mode' }).click();
  await page.getByRole('button', { name: 'Choose night essentials' }).click();

  const dialog = page.getByRole('dialog', { name: 'Night essentials' });
  await expect(dialog).toBeVisible();
  await dialog.getByRole('checkbox').first().check();
  await dialog.getByRole('button', { name: 'Save essentials' }).click();

  const controls = page.locator('.hp-buttons > .pb');
  await expect(controls).toHaveCount(1);
  await page.reload();
  await expect(page.getByRole('button', { name: 'Switch to day mode' })).toBeVisible();
  await expect(page.locator('.hp-buttons > .pb')).toHaveCount(1);
});

// Spec 110 (FEAT-11 / FEUI-06): kiosk settings, exit lock, wake lock and offline shell.
test('sets a panel PIN and requires it to exit', { tag: '@smoke' }, async ({ page }) => {
  await signIn(page, ui.panel.path);
  await page.getByRole('button', { name: 'Panel kiosk settings' }).click();
  const settings = page.getByRole('dialog', { name: 'Panel kiosk' });
  await settings.getByLabel('Set PIN').fill('4821');
  await settings.getByRole('button', { name: 'Save kiosk settings' }).click();
  await expect(settings).toBeHidden();

  await ui.panel.exit(page).click();
  const exit = page.getByRole('dialog', { name: 'Exit panel?' });
  await exit.getByLabel('PIN').fill('0000');
  await exit.getByRole('button', { name: 'Exit panel' }).click();
  await expect(exit.getByRole('alert')).toContainText('not correct');

  await exit.getByLabel('PIN').fill('4821');
  await exit.getByRole('button', { name: 'Exit panel' }).click();
  await expect(page).toHaveURL(/\/groupdashboard$/);
});

test('requests and re-acquires a screen wake lock, then releases it on exit', async ({ page }) => {
  await page.addInitScript(() => {
    const state = { requests: 0, releases: 0, listeners: [] as (() => void)[] };
    (window as unknown as { __wake: { state: typeof state; releaseLock: () => void } }).__wake = {
      state,
      releaseLock: () => state.listeners.forEach((listener) => listener()),
    };
    Object.defineProperty(navigator, 'wakeLock', {
      configurable: true,
      value: {
        request: async () => {
          state.requests += 1;
          return {
            released: false,
            release: async () => { state.releases += 1; },
            addEventListener: (_type: 'release', listener: () => void) => { state.listeners.push(listener); },
          };
        },
      },
    });
  });
  await signIn(page, ui.panel.path);
  await expect.poll(() => page.evaluate(() => (window as unknown as { __wake: { state: { requests: number } } }).__wake.state.requests)).toBeGreaterThan(0);
  // A browser-initiated release while visible must be re-acquired.
  const before = await page.evaluate(() => (window as unknown as { __wake: { state: { requests: number } } }).__wake.state.requests);
  await page.evaluate(() => (window as unknown as { __wake: { releaseLock: () => void } }).__wake.releaseLock());
  await expect.poll(() => page.evaluate(() => (window as unknown as { __wake: { state: { requests: number } } }).__wake.state.requests)).toBeGreaterThan(before);
  await ui.panel.exit(page).click();
  await expect.poll(() => page.evaluate(() => (window as unknown as { __wake: { state: { releases: number } } }).__wake.state.releases)).toBeGreaterThan(0);
});

test('explains an unsupported wake lock instead of failing', async ({ page }) => {
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'wakeLock', { configurable: true, value: undefined });
  });
  await signIn(page, ui.panel.path);
  await page.getByRole('button', { name: 'Panel kiosk settings' }).click();
  await expect(page.getByRole('dialog', { name: 'Panel kiosk' })).toContainText('does not offer the Screen Wake Lock API');
});

test('reloads the cached app shell while offline', async ({ page, context }) => {
  await signIn(page, ui.panel.path);
  await page.goto(`${ui.panel.path}?sw=1`);
  await expect.poll(() => page.evaluate(async () => (await navigator.serviceWorker.getRegistrations()).length)).toBeGreaterThan(0);
  await page.evaluate(async () => {
    await navigator.serviceWorker.ready;
  });
  await expect.poll(() => page.evaluate(() => Boolean(navigator.serviceWorker.controller))).toBe(true);
  const cacheNames = await page.evaluate(() => caches.keys());
  expect(cacheNames.some((name) => name.startsWith('nodeherder-shell-') && name !== 'nodeherder-shell-dev')).toBe(true);
  const apiCached = await page.evaluate(async () => {
    const names = await caches.keys();
    for (const name of names) {
      const cache = await caches.open(name);
      const keys = await cache.keys();
      if (keys.some((request) => new URL(request.url).pathname.startsWith('/api'))) return true;
    }
    return false;
  });
  expect(apiCached).toBe(false);
  try {
    await context.setOffline(true);
    await page.reload();
    await expect.poll(async () => (await page.locator('#app').innerHTML()).length).toBeGreaterThan(0);
  } finally {
    await context.setOffline(false);
  }
});

test('requires the current PIN to change the exit lock and guards browser back', async ({ page }) => {
  await signIn(page, '/groupdashboard?lens=devices');
  await page.getByRole('link', { name: 'Panel mode', exact: true }).click();

  await page.getByRole('button', { name: 'Panel kiosk settings' }).click();
  let settings = page.getByRole('dialog', { name: 'Panel kiosk' });
  await settings.getByLabel('Set PIN').fill('4821');
  await settings.getByRole('button', { name: 'Save kiosk settings' }).click();
  await expect(settings).toBeHidden();

  // Replacing/removing the PIN must require the current one.
  await page.getByRole('button', { name: 'Panel kiosk settings' }).click();
  settings = page.getByRole('dialog', { name: 'Panel kiosk' });
  await settings.getByRole('button', { name: 'Remove exit PIN' }).click();
  await settings.getByRole('button', { name: 'Save kiosk settings' }).click();
  await expect(settings.getByRole('alert')).toContainText('current PIN');
  await settings.getByLabel('Current PIN').fill('4821');
  await settings.getByRole('button', { name: 'Save kiosk settings' }).click();
  await expect(settings).toBeHidden();

  // Re-set the PIN, then browser back must open the exit prompt instead of leaving.
  await page.getByRole('button', { name: 'Panel kiosk settings' }).click();
  settings = page.getByRole('dialog', { name: 'Panel kiosk' });
  await settings.getByLabel('Set PIN').fill('4821');
  await settings.getByRole('button', { name: 'Save kiosk settings' }).click();
  await expect(settings).toBeHidden();

  await page.goBack();
  const exit = page.getByRole('dialog', { name: 'Exit panel?' });
  await expect(exit).toBeVisible();
  await exit.getByRole('button', { name: 'Stay on panel' }).click();
  await expect(page).toHaveURL(/\/panel/);
});
