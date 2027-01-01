import {
  test,
  expect,
  signIn,
  signInAutomationHub,
  AUTOMATION_HUB_API,
  HUB_API,
  dragBetween,
  pushDeviceUpdate,
  APP_WS_URL,
} from './support/fixtures';
import { APP_ORIGIN } from './support/ports';
import { ui } from './support/ui';
import { MOCK } from './support/mock';
import type { Page } from '@playwright/test';
import { readFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import type { ConnectionInstance, IntegrationResource } from '../src/types/integrations';

/** Seed only the isolated Go fixture; production persistence and source admission remain real. */
async function mixedHomeFixture(page: Page) {
  await signInAutomationHub(page, '/integrations');
  expect((await page.request.post(`${AUTOMATION_HUB_API}/__test/connections/reset`)).status()).toBe(204);
  const current = (await (await page.request.get(`${AUTOMATION_HUB_API}/home/layout`)).json()).data;
  const saved = await page.request.put(`${AUTOMATION_HUB_API}/home/layout`, {
    headers: { 'Origin': APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': current.etag },
    data: {
      ...current,
      blocks: ['Living room', 'Garden'].map((name, index) => ({
        id: `browser-area-${index}`,
        kind: 'group',
        name,
        cards: [],
      })),
    },
  });
  expect(saved.status()).toBe(200);
  await page.reload();
  await ui.integrations.setup(page, 'Bin collections', 'WhenIsBins');
  await page.getByRole('textbox', { name: 'Postcode', exact: true }).fill('XX1 1XX');
  await page.getByRole('button', { name: 'Find address' }).click();
  await page
    .getByRole('combobox', { name: 'Choose your address' })
    .selectOption({ label: '1 Synthetic Street, Test Town' });
  await page.getByRole('button', { name: 'Save integration' }).click();
  await expect(page.getByRole('link', { name: 'Open WhenIsBins integration', exact: true })).toBeVisible();
  await page.goto('/groupdashboard');
  await expect(page.getByRole('button', { name: 'Edit layout' })).toBeEnabled();
}

async function selectHomeSource(page: Page, label: string) {
  const source = page.getByRole('combobox', { name: 'Device or integration' });
  await source.click();
  await expect(page.getByRole('listbox', { name: 'Device or integration' })).toBeVisible();
  await source.fill(label);
  await page.getByRole('option', { name: label, exact: true }).click();
}

/** Supply three local services to exercise Panel's detailed summary rows without provider traffic. */
async function showThreeServiceSchedule(page: Page) {
  await page.route(`${HUB_API}/integrations/instances`, async (route) => {
    const response = await route.fetch({ url: route.request().url().replace(HUB_API, AUTOMATION_HUB_API) });
    const payload = (await response.json()) as { data: ConnectionInstance[]; error: null };
    for (const instance of payload.data) {
      const resource = instance.resources[0];
      if (!resource || resource.contract_version !== 'waste_schedule/v1') continue;
      const original = resource.services[0];
      resource.services = [
        {
          ...original,
          service_id: '00000000-0000-4000-8000-000000000001',
          name: 'Black bin',
          waste_type: 'refuse',
          bin_colour: 'black',
        },
        {
          ...original,
          service_id: '00000000-0000-4000-8000-000000000002',
          name: 'Brown bin',
          waste_type: 'garden',
          bin_colour: 'brown',
        },
        original,
      ];
    }
    await route.fulfill({ response, json: payload });
  });
}

/** Load a reviewed integration resource fixture for browser-only synthetic placements. */
async function integrationFixture(name: string): Promise<IntegrationResource> {
  return JSON.parse(
    await readFile(resolve(process.cwd(), `src/__tests__/fixtures/integrations/${name}.json`), 'utf8')
  ) as IntegrationResource;
}

/** Let responsive sidebar/theme transitions finish before measuring or capturing the view. */
async function settleHomeView(page: Page) {
  await page.evaluate(async () => {
    const raf = () => new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    await raf();
    await raf();
    const transitions = document
      .getAnimations()
      .filter((animation) => Number.isFinite(animation.effect?.getComputedTiming().endTime));
    await Promise.allSettled(transitions.map((animation) => animation.finished));
  });
  // The masonry writes row spans from ResizeObserver callbacks and re-checks the result on a
  // later frame, so blocks can still move after the transition wait. Hold until two
  // consecutive frames agree; a fixed frame count races the reflow on a loaded runner.
  await page.evaluate(async () => {
    const raf = () => new Promise<void>((resolve) => requestAnimationFrame(() => resolve()));
    const signature = () =>
      Array.from(document.querySelectorAll<HTMLElement>('.nh-home-block'))
        .map((block) => `${block.style.gridRowEnd}|${block.classList.contains('is-first-row')}`)
        .join(',');
    let previous = signature();
    for (let frame = 0; frame < 30; frame++) {
      await raf();
      const current = signature();
      if (current === previous) return;
      previous = current;
    }
  });
}

/** Measure after observer/paint settlement at each required width in both themes. */
async function checkHomeGeometry(page: Page, panel = false) {
  const original = page.viewportSize()!;
  for (const theme of ['light', 'dark']) {
    const toggle = page.getByRole('button', { name: `Switch to ${theme} mode`, exact: true });
    if (await toggle.count()) await toggle.click();
    for (const width of [390, 1024, 1280, 1440, 1680]) {
      await page.setViewportSize({ width, height: 844 });
      await settleHomeView(page);
      await expect
        .poll(() =>
          page.evaluate(() => {
            const containers = [
              document.documentElement,
              // Remove badges intentionally extend into the page padding. Check scrolling
              // containers and actual card bounds without treating that decoration as clipping.
              ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main')),
            ];
            const blocks = Array.from(document.querySelectorAll<HTMLElement>('.nh-home-block, .hp-buttons > article'));
            return {
              overflow: containers
                .filter((node) => node.scrollWidth > node.clientWidth + 1)
                .map((node) => ({
                  name: node.className || node.tagName,
                  width: node.clientWidth,
                  scroll: node.scrollWidth,
                })),
              clipped: blocks
                .filter((node) => {
                  const box = node.getBoundingClientRect();
                  return box.left < -1 || box.right > innerWidth + 1;
                })
                .map((node) => ({
                  name: node.className,
                  left: node.getBoundingClientRect().left,
                  right: node.getBoundingClientRect().right,
                  viewport: innerWidth,
                })),
            };
          })
        )
        .toEqual({ overflow: [], clipped: [] });
      if (panel) {
        const summary = page.locator('.nh-integration-tile.is-summary');
        await expect(summary).toBeVisible();
        const bounds = await summary.evaluate((element) => ({
          width: element.getBoundingClientRect().width,
          available: element.parentElement!.clientWidth,
          rem: parseFloat(getComputedStyle(document.documentElement).fontSize),
          rowCount: element.querySelectorAll('.nh-integration-rows li').length,
          rowFont: parseFloat(getComputedStyle(element.querySelector('.nh-integration-rows')!).fontSize),
        }));
        expect(bounds.width).toBeLessThanOrEqual(24 * bounds.rem + 1);
        expect(bounds.width).toBeGreaterThanOrEqual(Math.min(bounds.available, 24 * bounds.rem) - 1);
        expect(bounds.rowCount).toBe(3);
        expect(bounds.rowFont).toBeGreaterThanOrEqual(bounds.rem);
      }
      if (!panel)
        await expect
          .poll(() =>
            page.locator('.nh-home-block').evaluateAll((nodes) => {
              const boxes = nodes.map((node) => node.getBoundingClientRect());
              return boxes.some((a, index) =>
                boxes
                  .slice(index + 1)
                  .some(
                    (b) =>
                      Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 &&
                      Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1
                  )
              );
            })
          )
          .toBe(false);
    }
  }
  await page.setViewportSize(original);
  await settleHomeView(page);
}

/**
 * The Home observation tile must look like the other tiles, and open the radar from anywhere on it.
 *
 * Both halves are regressions. The tile styled itself with four custom properties the theme layer
 * does not define, so the hardcoded fallback won on every theme and the border rendered as a
 * near-white outline on a dark dashboard. And it carried a primary-coloured button inside a card,
 * which no neighbouring tile has and which left the rest of the tile inert. Measuring the computed
 * border colour is the only way to catch the first: an undefined token with a fallback is invisible
 * to types, to unit tests and to review.
 */
test('the wireless observation tile shares the tile styling and links from the whole card', async ({ page }) => {
  await mixedHomeFixture(page);
  // The fixture leaves the page on Home, where there is no catalog.
  await page.goto('/integrations');
  await ui.integrations.setup(page, 'Wireless observation', 'Enrolled sensors');
  const original = (await (await page.request.get(`${AUTOMATION_HUB_API}/home/layout`)).json()).data;
  const headers = { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': original.etag };
  const added = {
    ...original,
    blocks: [
      ...original.blocks,
      { id: 'observation-block', kind: 'card', name: '', cards: [{ id: 'observation-card', kind: 'observation', panel: true }] },
    ],
  };
  // Restored in `finally`, like every other test in this file: the hubs are shared by the whole
  // run, so a test that leaves its layout behind changes what the next one sees. This one did not,
  // and its block survived into whichever spec ran afterwards.
  try {
    expect((await page.request.put(`${AUTOMATION_HUB_API}/home/layout`, { headers, data: added })).status()).toBe(200);
    await page.goto(ui.home.path);
    await settleHomeView(page);

    const tile = page.locator('[data-card-id="observation-card"] .nh-observation-tile');
    await expect(tile).toBeVisible();

    const border = await tile.evaluate((element) => {
      const style = getComputedStyle(element);
      const probe = document.createElement('span');
      probe.style.color = style.getPropertyValue('--nh-border');
      document.body.append(probe);
      const expected = getComputedStyle(probe).color;
      probe.remove();
      return { actual: style.borderTopColor, expected, width: style.borderTopWidth };
    });
    // The tile must paint the theme's border colour, not a fallback hex.
    expect(border.width).toBe('1px');
    expect(border.actual).toBe(border.expected);

    // The link covers the tile, so the middle of the card is clickable rather than only the title.
    const link = tile.locator('.nh-observation-link');
    await expect(link).toHaveAttribute('href', /wireless/);
    const box = (await tile.boundingBox())!;
    await page.mouse.click(box.x + box.width / 2, box.y + box.height - 8);
    await expect(page.getByRole('heading', { name: 'Wireless observation', exact: true })).toBeVisible();
  } finally {
    const latest = (await (await page.request.get(`${AUTOMATION_HUB_API}/home/layout`)).json()).data;
    await page.request.put(`${AUTOMATION_HUB_API}/home/layout`, {
      headers: { ...headers, 'If-Match': latest.etag },
      data: { ...original, revision: latest.revision, etag: latest.etag },
    });
  }
});

test('standalone cards keep their section order without a separate heading', async ({ page }, info) => {
  // Density and width sweeps are intentional geometry coverage, not a soak loop.
  test.slow();
  await mixedHomeFixture(page);
  const instances = (await (await page.request.get(`${AUTOMATION_HUB_API}/integrations/instances`)).json()).data;
  const instance = instances[0];
  const resource = instance.resources[0];
  const current = (await (await page.request.get(`${AUTOMATION_HUB_API}/home/layout`)).json()).data;
  const deviceCard = (id: string, deviceId: string, expose: string) => ({
    id, kind: 'device', panel: true, device_id: deviceId, expose,
  });
  const light = '0x0000000000000002';
  const dial = '0x0000000000000001';
  const blocks = [
    { id: 'living', kind: 'group', name: 'Living room', cards: [
      deviceCard('state', light, 'state'), deviceCard('brightness', light, 'brightness'), deviceCard('action', dial, 'action'),
    ] },
    { id: 'garden', kind: 'group', name: 'Garden', cards: [deviceCard('garden-light', light, 'state')] },
    { id: 'kitchen', kind: 'group', name: 'Test Area 2', cards: [deviceCard('kitchen-light', light, 'state')] },
    { id: 'bins-block', kind: 'card', name: '', cards: [{
      id: 'bins-card', kind: 'waste_summary', panel: true, instance_id: instance.id, resource_id: resource.resource_id,
    }] },
  ];
  const saved = await page.request.put(`${AUTOMATION_HUB_API}/home/layout`, {
    headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': current.etag },
    data: { ...current, blocks },
  });
  expect(saved.status()).toBe(200);
  await page.reload();
  await expect(page.locator('[data-card-id="bins-card"]')).toBeVisible();
  const sections = page.locator('.nh-home .q-section');
  await expect(sections).toHaveCount(4);
  expect(await sections.evaluateAll((nodes) => nodes.map((node) => node.getAttribute('data-home-block')))).toEqual([
    'living', 'garden', 'kitchen', 'bins-block',
  ]);
  const binsSection = page.locator('.q-section[data-home-block="bins-block"]');
  await expect(binsSection.locator('h2')).toHaveCount(0);
  await expect(binsSection.locator('[data-card-id="bins-card"]')).toBeVisible();
  await page.screenshot({ path: info.outputPath('aligned-home-cards.png'), fullPage: true });

  await page.evaluate(() => document.documentElement.setAttribute('data-density', 'compact'));
  await settleHomeView(page);
  await ui.home.editLayout(page);
  await expect(page.getByRole('button', { name: 'Edit section Garden', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Delete Bin collections', exact: true })).toBeVisible();
  await page.screenshot({ path: info.outputPath('aligned-home-cards-edit.png'), fullPage: true });
  await ui.home.done(page);
});


test('read-only sections share the edit block grid and theme-tinted card surfaces', async ({ page }) => {
  test.slow();
  await page.setViewportSize({ width: 1680, height: 1000 });
  await mixedHomeFixture(page);
  const instances = (await (await page.request.get(`${AUTOMATION_HUB_API}/integrations/instances`)).json()).data;
  const instance = instances[0];
  const resource = instance.resources[0];
  const current = (await (await page.request.get(`${AUTOMATION_HUB_API}/home/layout`)).json()).data;
  const deviceCard = (id: string, deviceId: string, expose: string) => ({
    id, kind: 'device', panel: true, device_id: deviceId, expose,
  });
  const light = '0x0000000000000002';
  const blocks = [
    { id: 'living', kind: 'group', name: 'Living room', cards: [deviceCard('state', light, 'state')] },
    { id: 'garden', kind: 'group', name: 'Garden', cards: [deviceCard('garden-light', light, 'brightness')] },
    { id: 'kitchen', kind: 'group', name: 'Kitchen', cards: [deviceCard('kitchen-light', light, 'state')] },
    { id: 'bins-block', kind: 'card', name: '', cards: [{
      id: 'bins-card', kind: 'waste_summary', panel: true, instance_id: instance.id, resource_id: resource.resource_id,
    }] },
    { id: 'standalone-light', kind: 'card', name: '', cards: [deviceCard('standalone-state', light, 'state')] },
  ];
  const saved = await page.request.put(`${AUTOMATION_HUB_API}/home/layout`, {
    headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': current.etag },
    data: { ...current, blocks },
  });
  expect(saved.status()).toBe(200);
  await page.reload();
  await expect(page.locator('.nh-home-block')).toHaveCount(5);
  await settleHomeView(page);

  const geometry = () =>
    page.locator('.nh-home-block').evaluateAll((nodes) =>
      nodes.map((node) => {
        const box = node.getBoundingClientRect();
        return { id: node.getAttribute('data-home-block'), x: Math.round(box.left), width: Math.round(box.width) };
      })
    );
  const viewGeometry = await geometry();
  expect(viewGeometry.map((block) => block.id)).toEqual([
    'living', 'garden', 'kitchen', 'bins-block', 'standalone-light',
  ]);
  const widths = viewGeometry.filter((block) => block.id !== 'standalone-light').map((block) => block.width);
  expect(Math.max(...widths) - Math.min(...widths)).toBeLessThanOrEqual(1);
  const cardFits = (blockId: string, cardSelector: string) =>
    page.evaluate(({ blockId, cardSelector }) => {
      const content = document.querySelector<HTMLElement>(`[data-home-block="${blockId}"] .nh-home-block-content`)!;
      const card = content.querySelector<HTMLElement>(cardSelector)!;
      return {
        widthDelta: Math.abs(card.getBoundingClientRect().width - content.getBoundingClientRect().width),
        bottomGap: content.getBoundingClientRect().bottom - card.getBoundingClientRect().bottom,
      };
    }, { blockId, cardSelector });
  const binsFit = await cardFits('bins-block', '.qi-card');
  expect(binsFit.widthDelta).toBeLessThan(1);
  expect(binsFit.bottomGap).toBeLessThan(40);
  const standaloneFit = await cardFits('standalone-light', '.q-card');
  expect(standaloneFit.widthDelta).toBeLessThan(1);
  const resolvedSurface = () =>
    page.evaluate(() => {
      const probe = document.createElement('span');
      probe.style.color = 'var(--nh-surface)';
      document.body.append(probe);
      const colour = getComputedStyle(probe).color;
      probe.remove();
      return colour;
    });
  const neutralSurfaces = async (selector: string) => {
    const surface = await resolvedSurface();
    const backgrounds = await page.locator(selector).evaluateAll((nodes) =>
      nodes.map((node) => getComputedStyle(node).backgroundColor)
    );
    expect(backgrounds.length).toBeGreaterThan(0);
    expect(new Set(backgrounds)).toEqual(new Set([surface]));
  };
  const kindTintedSurfaces = async (selector: string) => {
    const comparisons = await page.locator(selector).evaluateAll((nodes) =>
      nodes.map((node) => {
        const style = getComputedStyle(node);
        const kind = (node as HTMLElement).style.getPropertyValue('--kind').trim() || 'var(--nh-kind-misc)';
        const binary = node.classList.contains('is-binary');
        const probe = document.createElement('span');
        probe.style.borderTopColor = `color-mix(in srgb, ${kind} ${binary ? 30 : 18}%, var(--nh-border))`;
        probe.style.backgroundImage = binary
          ? `linear-gradient(150deg, color-mix(in srgb, ${kind} 13%, var(--nh-surface)) 0%, color-mix(in srgb, ${kind} 5%, var(--nh-surface)) 60%, var(--nh-surface) 100%)`
          : `linear-gradient(180deg, color-mix(in srgb, ${kind} 6%, var(--nh-surface)) 0%, var(--nh-surface) 82%)`;
        document.body.append(probe);
        const expectedBorder = getComputedStyle(probe).borderTopColor;
        const expectedBackground = getComputedStyle(probe).backgroundImage;
        probe.remove();
        return {
          ok: style.borderTopColor === expectedBorder && style.backgroundImage === expectedBackground,
          actualBorder: style.borderTopColor,
          expectedBorder,
          actualBackground: style.backgroundImage,
          expectedBackground,
        };
      })
    );
    expect(comparisons.length).toBeGreaterThan(0);
    expect(comparisons.filter((item) => !item.ok)).toEqual([]);
  };
  for (const { theme, mode } of [
    { theme: 'fleece', mode: 'dark' },
    { theme: 'fleece', mode: 'light' },
    { theme: 'graphite', mode: 'dark' },
    { theme: 'ember', mode: 'dark' },
  ]) {
    await page.evaluate(({ theme, mode }) => {
      const key = 'nodeherder_theme';
      const current = JSON.parse(localStorage.getItem(key) || '{}');
      localStorage.setItem(key, JSON.stringify({
        ...current, v: 1, theme, mode, accent: 'theme', density: 'comfortable', radius: 14, fontScale: 100, effects: true,
      }));
    }, { theme, mode });
    await page.reload();
    await expect(page.locator('.nh-home-block')).toHaveCount(5);
    await settleHomeView(page);
    expect(await geometry()).toEqual(viewGeometry);
    await kindTintedSurfaces('.nh-home .q-card.is-tone-neutral, .nh-home .q-card.is-tone-ok');
  }

  await ui.home.editLayout(page);
  await expect(page.locator('.nh-home-edit-surface')).toHaveCount(5);
  await settleHomeView(page);
  const editGeometry = await geometry();
  expect(editGeometry).toEqual(viewGeometry);
  await neutralSurfaces('.nh-home-edit-surface .nh-tile:not(.is-alert):not(.is-not-reporting):not(.is-freshness-quiet):not(.is-freshness-stale)');
  await ui.home.done(page);
});

test('group focus shows only curated Home cards in a bounded compact grid', { tag: '@responsive' }, async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await signIn(page, ui.home.path);
  await expect(ui.home.groupTitles(page)).toHaveCount(MOCK.groups.length);
  const area = ui.home.area(page, 'Test Area 1');
  const homeCards = area.locator('.q-card');
  await expect(homeCards.first()).toBeVisible();
  const homeCount = await homeCards.count();
  const homeHeights = await area.locator('.q-card').evaluateAll((nodes) =>
    Object.fromEntries(nodes.map((node) => [
      node.getAttribute('data-card-id'),
      Math.round(node.getBoundingClientRect().height),
    ]))
  );
  await expect(page.locator('.q-focus-btn')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Focus Test Area 1', exact: true })).toHaveAttribute(
    'aria-label',
    'Focus Test Area 1'
  );
  await area.locator('.q-section-head').click();
  await expect(page).toHaveURL(/focus=/);
  await expect(page.locator('.q-focus-title p')).toContainText(`${homeCount} reading`);
  await expect(page.locator('.q-focus-title p')).toContainText('only cards placed on Home');
  await expect(page.locator('.q-focus .q-card')).toHaveCount(homeCount);
  const focusHeights = await page.locator('.q-focus .q-card').evaluateAll((nodes) =>
    Object.fromEntries(nodes.map((node) => [
      node.getAttribute('data-card-id'),
      Math.round(node.getBoundingClientRect().height),
    ]))
  );
  expect(focusHeights).toEqual(homeHeights);
  const columns = await page.locator('.q-focus .q-grid').evaluate((element) =>
    getComputedStyle(element).gridTemplateColumns.split(' ').length
  );
  expect(columns).toBe(4);
  const gridWidth = await page.locator('.q-focus .q-grid').evaluate((element) => element.getBoundingClientRect().width);
  expect(gridWidth).toBeLessThanOrEqual(65 * 16 + 1);
});

test('Home keeps a compact two-column card grid on phones', { tag: '@responsive' }, async ({ page }, info) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const socket = MOCK.atticSocket.id;
  const sparkRequests: unknown[] = [];
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = await response.json();
    const device = state.devices.find((item: { id: string }) => item.id === socket);
    if (device) {
      device.availability = 'online';
      device.last_seen = Date.now();
      if (device.exposes?.power) device.exposes.power.data = 66;
    }
    await route.fulfill({ response, json: state });
  });
  await page.route('**/api/metrics/query', async (route) => {
    const request = route.request().postDataJSON();
    if (request?.deviceIds?.[0] !== socket || !request?.exposes?.includes('power')) {
      await route.fallback();
      return;
    }
    sparkRequests.push(request);
    const from = Date.parse(request.time.from);
    const to = Date.parse(request.time.to);
    const points = Array.from({ length: 8 }, (_, index) => ({
      timestamp: from + Math.round(((to - from) * index) / 7),
      value: 50 + index * 4,
    }));
    await route.fulfill({
      json: [{
        expose: 'power',
        values: [{
          device_id: socket,
          unit: 'W',
          value: { name: 'power', type: 'numeric', from, to, partial: false, data: points },
        }],
      }],
    });
  });
  await signIn(page, ui.home.path);
  const area = ui.home.area(page, 'Test Area 1');
  await expect(area.locator('.q-card').first()).toBeVisible();
  const grid = area.locator('.q-grid');
  expect(await grid.evaluate((element) => getComputedStyle(element).gridTemplateColumns.split(' ').length)).toBe(2);
  const header = await area.evaluate((section) => {
    const mark = section.querySelector('.q-section-mark')!.getBoundingClientRect();
    const gridTop = section.querySelector('.q-grid')!.getBoundingClientRect().top;
    const trigger = section.querySelector('.q-section-trigger')!.getBoundingClientRect();
    return {
      gap: gridTop - mark.bottom,
      triggerHeight: trigger.height,
      coarsePointer: matchMedia('(pointer: coarse)').matches,
    };
  });
  expect(header.gap).toBeLessThanOrEqual(16);
  if (header.coarsePointer) expect(header.triggerHeight).toBeGreaterThanOrEqual(44);
  const gridWidth = await grid.evaluate((element) => element.getBoundingClientRect().width);
  const cards = await area
    .locator('.q-card:not(.q-role-featured):not(.q-role-wide)')
    .evaluateAll((nodes) =>
      nodes.map((node) => {
        const box = node.getBoundingClientRect();
        return { top: Math.round(box.top), width: Math.round(box.width) };
      })
    );
  expect(cards.length).toBeGreaterThan(1);
  expect(cards.every((card) => card.width <= Math.round((gridWidth - 8) / 2) + 1)).toBe(true);
  expect(new Set(cards.map((card) => card.top)).size).toBeLessThan(cards.length);
  await page.screenshot({ path: info.outputPath('home-mobile-two-column.png'), fullPage: true });

  // Edit layout stays a full-width row list because EntityTiles do not fit half-width edit cells.
  await ui.home.editLayout(page);
  const editGrid = area.locator('.q-edit-grid');
  const editGridWidth = await editGrid.evaluate((element) => element.getBoundingClientRect().width);
  const editWidths = await editGrid.locator(':scope > .nh-home-card').evaluateAll((nodes) =>
    nodes.map((node) => node.getBoundingClientRect().width)
  );
  expect(editWidths.length).toBeGreaterThan(0);
  expect(editWidths.every((width) => width >= editGridWidth - 2)).toBe(true);
  await ui.home.done(page);

  // Synthetic layout exercises every mobile span branch: compact, integration, tall, wide,
  // featured, long-tag integration, standalone device/integration and presence overview.
  const deviceCard = (id: string, expose: string, size?: 'featured' | 'tall' | 'wide') => ({
    id,
    kind: 'device',
    panel: true,
    device_id: socket,
    expose,
    ...(size ? { size } : {}),
  });
  const weatherInstance = {
    id: 'weather-phone',
    name: 'Weather phone',
    provider_key: 'weather/open_meteo',
    revision: 1,
    etag: '"synthetic-1"',
    enabled: true,
    status: 'ready',
    postcode: '',
    credential_slots: [],
    runs: [],
    credential_configured: false,
    resources: [{ ...(await integrationFixture('weather')), instance_id: 'weather-phone' }],
    schedule: null,
    last_error: null,
    updated_at: '2026-10-29T14:05:00Z',
  };
  const airResource = {
    ...(await integrationFixture('airquality')),
    instance_id: 'air-phone',
    category: 'unhealthy_sensitive',
  } as IntegrationResource;
  const airInstance = {
    id: 'air-phone',
    name: 'Air phone',
    provider_key: 'air_quality/open_meteo',
    revision: 1,
    etag: '"synthetic-1"',
    enabled: true,
    status: 'ready',
    postcode: '',
    credential_slots: [],
    runs: [],
    credential_configured: false,
    resources: [airResource],
    schedule: null,
    last_error: null,
    updated_at: '2026-10-29T14:05:00Z',
  };
  const weatherCard = (id: string) => ({
    id,
    kind: 'weather',
    panel: true,
    instance_id: weatherInstance.id,
    resource_id: 'weather-resource',
  });
  const layout = {
    version: 1,
    revision: 1,
    etag: '"synthetic-phone"',
    blocks: [
      {
        id: 'phone-group',
        kind: 'group',
        name: 'Phone group',
        cards: [
          deviceCard('compact-state', 'state'),
          weatherCard('weather-tile'),
          deviceCard('tall-power', 'power', 'tall'),
          deviceCard('wide-power', 'power', 'wide'),
          deviceCard('featured-power', 'power', 'featured'),
          { id: 'air-quality-long', kind: 'air_quality', panel: true, instance_id: airInstance.id, resource_id: 'air-quality-resource' },
        ],
      },
      { id: 'standalone-phone-device', kind: 'card', name: '', cards: [deviceCard('standalone-device', 'state')] },
      { id: 'standalone-phone-weather', kind: 'card', name: '', cards: [weatherCard('standalone-weather')] },
      { id: 'overview-phone', kind: 'card', name: '', cards: [{ id: 'overview-phone-card', kind: 'presence_overview', panel: true }] },
    ],
  };
  await page.route('**/api/home/layout', async (route) => {
    if (route.request().method() !== 'GET') return route.continue();
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: layout, error: null }) });
  });
  await page.route('**/api/integrations/instances', async (route) => {
    if (route.request().method() !== 'GET') return route.continue();
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: [weatherInstance, airInstance], error: null }) });
  });
  sparkRequests.length = 0;
  await page.reload();

  const group = ui.home.area(page, 'Phone group');
  const groupGrid = group.locator('.q-grid');
  const phoneGridWidth = await groupGrid.evaluate((element) => element.getBoundingClientRect().width);
  const halfWidth = (phoneGridWidth - 8) / 2;
  const featured = group.locator('.q-card.q-role-featured');
  const tall = group.locator('.q-card.q-role-tall');
  const wide = group.locator('.q-card.q-role-wide');
  await expect(featured).toBeVisible();
  await expect(featured.locator('.q-chart')).toBeVisible();
  await expect(tall.locator('.q-chart')).toBeVisible();
  await expect(wide.locator('.q-chart')).toHaveCount(0);
  await expect.poll(() => sparkRequests.length).toBeGreaterThan(0);
  const boxes = await group.locator('.q-grid > *').evaluateAll((nodes) =>
    nodes.map((node) => {
      const box = node.getBoundingClientRect();
      const card = node.querySelector<HTMLElement>('.q-card, .qi-card') ?? node;
      return {
        key: card.getAttribute('data-home-card') ?? card.getAttribute('data-card-id') ?? '',
        role: card.className,
        top: Math.round(box.top),
        width: Math.round(card.getBoundingClientRect().width),
        height: Math.round(card.getBoundingClientRect().height),
      };
    })
  );
  const boxFor = (id: string) => boxes.find((box) => box.key === id)!;
  // Every section card (including featured/tall/wide roles) is a compact half-width tile;
  // no phone card becomes a huge full-width Power card. Chart rows grow only as needed.
  expect(boxes.every((box) => box.width <= Math.round(halfWidth) + 2)).toBe(true);
  expect(boxFor('compact-state').top).toBe(boxFor('weather-tile').top);
  expect(boxFor('compact-state').height).toBe(boxFor('weather-tile').height);
  expect(boxFor('tall-power').height).toBe(boxFor('wide-power').height);
  expect(boxFor('featured-power').height).toBe(boxFor('air-quality-long').height);
  expect(boxFor('tall-power').height).toBeGreaterThan(boxFor('compact-state').height);
  const tallChartBox = await tall.locator('.q-chart').boundingBox();
  const tallCardBox = await tall.boundingBox();
  expect(tallChartBox!.width).toBeGreaterThan(20);
  expect(tallChartBox!.height).toBeGreaterThan(10);
  expect(tallChartBox!.y + tallChartBox!.height).toBeLessThanOrEqual(tallCardBox!.y + tallCardBox!.height + 1);
  if (await page.evaluate(() => matchMedia('(pointer: coarse)').matches)) {
    const tallToggleBox = await tall.locator('button.nh-tile-ic').boundingBox();
    expect(tallChartBox!.y - (tallToggleBox!.y + tallToggleBox!.height)).toBeGreaterThanOrEqual(8);
  }

  const standaloneDevice = page.locator('[data-home-block="standalone-phone-device"] .q-card');
  const standaloneWeather = page.locator('[data-home-block="standalone-phone-weather"] .qi-card');
  const standaloneDeviceGridWidth = await page
    .locator('[data-home-block="standalone-phone-device"] .q-grid')
    .evaluate((element) => element.getBoundingClientRect().width);
  const standaloneWeatherGridWidth = await page
    .locator('[data-home-block="standalone-phone-weather"] .q-grid')
    .evaluate((element) => element.getBoundingClientRect().width);
  expect(Math.abs((await standaloneDevice.boundingBox())!.width - standaloneDeviceGridWidth)).toBeLessThanOrEqual(2);
  expect(Math.abs((await standaloneWeather.boundingBox())!.width - standaloneWeatherGridWidth)).toBeLessThanOrEqual(2);

  const overview = page.locator('[data-home-block="overview-phone"]');
  await expect(overview.locator('.nh-overview-card')).toBeVisible();
  const overviewGridWidth = await overview.locator('.q-grid').evaluate((element) => element.getBoundingClientRect().width);
  expect(Math.abs((await overview.locator('.nh-overview-card').boundingBox())!.width - overviewGridWidth)).toBeLessThanOrEqual(2);
  await page.screenshot({ path: info.outputPath('home-mobile-two-column-spans.png'), fullPage: true });

  // Small-phone 320px: two columns stay contained; the long air-quality tag ellipsizes inside its tile.
  await page.setViewportSize({ width: 320, height: 844 });
  await expect.poll(() => groupGrid.evaluate((element) => getComputedStyle(element).gridTemplateColumns.split(' ').length)).toBe(2);
  const narrowWidths = await group.locator('.q-grid > *').evaluateAll((nodes) =>
    nodes.map((node) => {
      const card = node.querySelector<HTMLElement>('.q-card, .qi-card') ?? node;
      return { width: Math.round(card.getBoundingClientRect().width), overflow: card.scrollWidth - card.clientWidth };
    })
  );
  const narrowGridWidth = await groupGrid.evaluate((element) => element.getBoundingClientRect().width);
  expect(narrowWidths.every((card) => card.width <= Math.ceil((narrowGridWidth - 8) / 2) + 1)).toBe(true);
  expect(narrowWidths.every((card) => card.overflow <= 1)).toBe(true);
  const longTagCard = group.locator('.qi-card[data-source-kind="air_quality"]');
  await expect(longTagCard.locator('.qi-tag')).toHaveAttribute('title', 'Unhealthy for sensitive groups');
  const tagFit = await longTagCard.evaluate((element) => {
    const tag = element.querySelector<HTMLElement>('.qi-tag')!;
    const card = element.getBoundingClientRect();
    const box = tag.getBoundingClientRect();
    return { leftGap: box.left - card.left, rightGap: card.right - box.right };
  });
  expect(tagFit.leftGap).toBeGreaterThanOrEqual(-1);
  expect(tagFit.rightGap).toBeGreaterThanOrEqual(-1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.setViewportSize({ width: 390, height: 844 });

  // Tablet/desktop media stays on the 12-column grid (featured is half-width, not full) and
  // restores the featured chart/history request once the phone rule no longer applies.
  await page.setViewportSize({ width: 1024, height: 900 });
  await expect
    .poll(() => groupGrid.evaluate((element) => getComputedStyle(element).gridTemplateColumns.split(' ').length))
    .toBe(12);
  const desktopFeatured = group.locator('.q-card.q-role-featured');
  await expect(desktopFeatured.locator('.q-chart')).toBeVisible();
  await expect.poll(() => sparkRequests.length).toBeGreaterThan(0);
  const desktopFeaturedWidth = await desktopFeatured.evaluate((element) => element.getBoundingClientRect().width);
  const desktopGridWidth = await groupGrid.evaluate((element) => element.getBoundingClientRect().width);
  expect(desktopFeaturedWidth).toBeLessThan(desktopGridWidth * 0.6);

  // Focus keeps its existing two-column phone grid and the full featured role/chart form.
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole('button', { name: 'Focus Phone group', exact: true }).click();
  const focusGrid = page.locator('.q-focus .q-grid');
  await expect(focusGrid.locator('.qi-card')).toHaveCount(2);
  expect(await focusGrid.evaluate((element) => getComputedStyle(element).gridTemplateColumns.split(' ').length)).toBe(2);
  const focusFeatured = focusGrid.locator('.q-card.q-role-featured');
  await expect(focusFeatured.locator('.q-chart')).toBeVisible();
  const focusGridWidth = await focusGrid.evaluate((element) => element.getBoundingClientRect().width);
  expect(Math.abs((await focusFeatured.boundingBox())!.width - focusGridWidth)).toBeLessThanOrEqual(2);
  const focusCompactWidth = (await focusGrid.locator('.q-card.q-role-status').first().boundingBox())!.width;
  expect(focusCompactWidth).toBeLessThan(focusGridWidth * 0.6);
});

test('Option 1 Quiet cards render live rings, selective hourly sparklines, footer ages and clickable headers', { tag: '@responsive' }, async ({
  page,
}, info) => {
  await page.setViewportSize({ width: 1440, height: 950 });
  const now = Date.now();
  const startingId = '0x00000000000000aa';
  const oldStaleId = '0x00000000000000ab';
  const offlineId = '0x00000000000000ac';
  const ids = {
    temp: '0x0000000000000012',
    disabled: '0x0000000000000005',
    door: '0x0000000000000007',
    light: '0x0000000000000009',
    light2: '0x000000000000000e',
    socket: '0x0000000000000011',
    socket2: '0x000000000000000f',
    dial: '0x000000000000000d',
    presence: '0x0000000000000013',
    alarm: '0x0000000000000014',
    smoke: '0x0000000000000015',
    air: '0x0000000000000016',
  };
  type HubDevice = {
    id: string;
    availability: string;
    last_seen: string;
    exposes: Record<string, {
      data: unknown;
      name?: string;
      type?: string;
      category?: string;
      access_mode?: string;
      values?: Record<string, unknown>;
    }>;
  };
  type SparkRequest = {
    exposes: string[];
    deviceIds: string[];
    time: { from: string; to: string };
    resolution: string;
  };
  await page.route('**/api/hubstate', async (route) => {
    const response = await route.fetch();
    const state = (await response.json()) as { devices: HubDevice[] };
    const byId = new Map(state.devices.map((device) => [device.id, device]));
    const online = (id: string) => {
      const device = byId.get(id);
      if (!device) return;
      device.availability = 'online';
      device.last_seen = new Date(now).toISOString();
    };
    online(ids.temp);
    online(ids.door);
    online(ids.light);
    online(ids.socket);
    online(ids.dial);
    online(ids.alarm);
    online(ids.smoke);
    online(ids.air);
    byId.get(ids.light)!.exposes.brightness.data = 184;
    byId.get(ids.light)!.exposes.state.data = 'ON';
    byId.get(ids.socket)!.exposes.power.data = 116.1;
    byId.get(ids.socket)!.exposes.state.data = 'ON';
    byId.get(ids.temp)!.exposes.temperature.data = 14.8;
    byId.get(ids.temp)!.exposes.humidity.data = 69.4;
    byId.get(ids.door)!.exposes.contact.data = true;
    byId.get(ids.air)!.exposes.co2.data = 612;
    byId.get(ids.dial)!.exposes.brightness.data = 127;
    byId.get(ids.alarm)!.exposes.alarm.data = 'unexpected';
    byId.get(ids.alarm)!.exposes.water_leak = {
      name: 'water_leak',
      type: 'binary',
      category: 'measurement',
      access_mode: 'read',
      data: true,
      values: { on: true, off: false },
    };
    byId.get(ids.smoke)!.exposes.smoke.data = false;
    const startingDevice: HubDevice = {
      ...byId.get(ids.temp)!,
      id: startingId,
      availability: 'unknown',
      last_seen: new Date(now - 39 * 60 * 1000).toISOString(),
      exposes: { ...byId.get(ids.temp)!.exposes },
    };
    byId.set(startingId, startingDevice);
    state.devices.push(startingDevice);
    const socketTemplate = byId.get(ids.socket)!;
    const socketCopy = (id: string, availability: string, ageMs: number): HubDevice => ({
      ...socketTemplate,
      id,
      availability,
      last_seen: new Date(now - ageMs).toISOString(),
      exposes: {
        ...socketTemplate.exposes,
        power: { ...socketTemplate.exposes.power, data: 70 },
      },
    });
    const oldStale = socketCopy(oldStaleId, 'online', 2 * 24 * 60 * 60 * 1000);
    byId.set(oldStaleId, oldStale);
    state.devices.push(oldStale);
    const offline = socketCopy(offlineId, 'offline', 30 * 60 * 1000);
    byId.set(offlineId, offline);
    state.devices.push(offline);
    const stale = byId.get(ids.presence)!;
    stale.availability = 'unknown';
    stale.last_seen = new Date(now - 2 * 24 * 60 * 60 * 1000).toISOString();
    stale.exposes.illuminance.data = 178;
    const staleOnline = (id: string, expose: string, value: number, ageMs = 2 * 24 * 60 * 60 * 1000) => {
      const device = byId.get(id)!;
      device.availability = 'online';
      device.last_seen = new Date(now - ageMs).toISOString();
      device.exposes[expose].data = value;
    };
    staleOnline(ids.light2, 'brightness', 100);
    staleOnline(ids.socket2, 'power', 80, 8 * 60 * 60 * 1000);
    await route.fulfill({ response, json: state });
  });
  const historyRequests: SparkRequest[] = [];
  await page.route('**/api/metrics/query', async (route) => {
    const request = route.request().postDataJSON() as SparkRequest;
    historyRequests.push(request);
    const expose = request.exposes?.[0];
    if (!expose || !Array.isArray(request.deviceIds) || request.deviceIds.length !== 1) {
      await route.fallback();
      return;
    }
    const from = Date.parse(request.time.from);
    const to = Date.parse(request.time.to);
    const points = Array.from({ length: 24 }, (_, index) => ({
      timestamp: from + Math.round(((to - from) * index) / 23),
      value: expose === 'power' ? 50 + index * 2 : 13 + index / 10,
    }));
    await route.fulfill({
      json: [{
        expose,
        values: [{
          device_id: request.deviceIds[0],
          unit: expose === 'power' ? 'W' : expose === 'co2' ? 'ppm' : expose === 'humidity' ? '%' : '°C',
          value: {
            name: expose,
            type: 'numeric',
            from,
            to,
            partial: false,
            resolution: request.resolution,
            data: points,
          },
        }],
      }],
    });
  });
  await signIn(page, ui.home.path);
  const card = (id: string, deviceId: string, expose: string, size?: 'tall' | 'wide') => ({
    id,
    kind: 'device',
    panel: true,
    device_id: deviceId,
    expose,
    ...(size ? { size } : {}),
  });
  const layout = {
    version: 1,
    revision: 1,
    etag: '"quiet-option-1"',
    blocks: [
      {
        id: 'quiet-living',
        kind: 'group',
        name: 'Living room',
        cards: [
          card('quiet-brightness', ids.light, 'brightness'),
          card('quiet-tall-brightness', ids.dial, 'brightness', 'tall'),
          card('quiet-power', ids.socket, 'power'),
          card('quiet-contact', ids.door, 'contact'),
          card('quiet-illuminance', ids.presence, 'illuminance'),
          card('quiet-alarm', ids.alarm, 'alarm'),
          card('quiet-water-leak', ids.alarm, 'water_leak'),
          card('quiet-smoke', ids.smoke, 'smoke'),
          card('quiet-stale-brightness', ids.light2, 'brightness', 'wide'),
          card('quiet-stale-power', ids.socket2, 'power'),
          card('quiet-old-stale-power', oldStaleId, 'power'),
          card('quiet-offline-power', offlineId, 'power'),
        ],
      },
      {
        id: 'quiet-attic',
        kind: 'group',
        name: 'Attic room',
        cards: [
          card('quiet-temp', ids.temp, 'temperature'),
          card('quiet-humidity', ids.temp, 'humidity'),
          card('quiet-co2', ids.air, 'co2'),
          card('quiet-energy', ids.socket, 'energy'),
          card('quiet-starting-humidity', startingId, 'humidity'),
          card('quiet-disabled-temp', ids.disabled, 'temperature'),
        ],
      },
    ],
  };
  await page.route('**/api/home/layout', async (route) => {
    if (route.request().method() !== 'GET') return route.continue();
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ data: layout, error: null }),
    });
  });
  historyRequests.length = 0;
  await page.reload();

  const living = ui.home.area(page, 'Living room');
  const attic = ui.home.area(page, 'Attic room');
  await expect(living.locator('.q-card')).toHaveCount(12);
  await expect(attic.locator('.q-card')).toHaveCount(6);

  // Power, Temperature, Humidity and CO₂ request hourly history; stale Power keeps its trend.
  const powerCard = living.locator('.q-card[data-home-quiet-card="quiet-power"]');
  const tempCard = attic.locator('.q-card[data-home-quiet-card="quiet-temp"]');
  const humidityCard = attic.locator('.q-card[data-home-quiet-card="quiet-humidity"]');
  const co2Card = attic.locator('.q-card[data-home-quiet-card="quiet-co2"]');
  const startingHumidityCard = attic.locator('.q-card[data-home-quiet-card="quiet-starting-humidity"]');
  const disabledTempCard = attic.locator('.q-card[data-home-quiet-card="quiet-disabled-temp"]');
  await expect(powerCard.locator('.q-chart')).toBeVisible();
  await expect(tempCard.locator('.q-chart')).toBeVisible();
  await expect(humidityCard.locator('.q-chart')).toBeVisible();
  await expect(co2Card.locator('.q-chart')).toBeVisible();
  await expect(startingHumidityCard.locator('.q-chart')).toBeVisible();
  await expect(startingHumidityCard.locator('.q-cue')).toBeVisible();
  await expect(disabledTempCard.locator('.nh-tile-value')).toHaveText('Disabled');
  await expect.poll(() => historyRequests.length).toBe(7);
  expect(
    historyRequests
      .map((request) => `${request.deviceIds[0]}:${request.exposes[0]}`)
      .sort()
  ).toEqual([
    `${ids.socket}:power`,
    `${ids.socket2}:power`,
    `${oldStaleId}:power`,
    `${ids.temp}:temperature`,
    `${ids.temp}:humidity`,
    `${ids.air}:co2`,
    `${startingId}:humidity`,
  ].sort());
  for (const request of historyRequests) {
    expect(request.resolution).toBe('1h');
    expect(Date.parse(request.time.to) - Date.parse(request.time.from)).toBe(24 * 60 * 60 * 1000);
  }
  for (const cardId of [
    'quiet-brightness',
    'quiet-tall-brightness',
    'quiet-energy',
    'quiet-illuminance',
    'quiet-contact',
    'quiet-alarm',
    'quiet-water-leak',
    'quiet-smoke',
    'quiet-stale-brightness',
    'quiet-offline-power',
    'quiet-disabled-temp',
  ]) {
    await expect(page.locator(`[data-home-quiet-card="${cardId}"] .q-chart`)).toHaveCount(0);
  }

  // Live ring stays on Brightness (184/254 -> 72%); Humidity uses the plain icon + sparkline.
  const brightnessRing = living.locator('[data-home-quiet-card="quiet-brightness"] .q-ring');
  await expect(brightnessRing).toBeVisible();
  expect(await brightnessRing.evaluate((element) => (element as HTMLElement).style.getPropertyValue('--q-ring'))).toBe('72');
  await expect(humidityCard.locator('.q-ring')).toHaveCount(0);
  await expect(humidityCard.locator('.q-icon-plain')).toBeVisible();
  await expect(startingHumidityCard.locator('.q-ring')).toHaveCount(0);
  await expect(living.locator('[data-home-quiet-card="quiet-brightness"] button.nh-tile-ic')).toBeVisible();

  // Binary readings are state-first with a semantic dot and keep the value text.
  const contactCard = living.locator('.q-card[data-home-quiet-card="quiet-contact"]');
  await expect(contactCard).toHaveClass(/is-binary/);
  await expect(contactCard.locator('.q-state-dot')).toHaveClass(/is-ok/);
  await expect(contactCard.locator('.nh-tile-value')).toContainText('Closed');
  const alarmCard = living.locator('.q-card[data-home-quiet-card="quiet-alarm"]');
  await expect(alarmCard).toHaveClass(/is-binary/);
  await expect(alarmCard).toHaveClass(/is-tone-muted/);
  await expect(alarmCard.locator('.nh-tile-value')).toHaveText('Unknown');
  await expect(alarmCard.locator('.q-state-dot')).toHaveCount(0);
  const leakCard = living.locator('.q-card[data-home-quiet-card="quiet-water-leak"]');
  await expect(leakCard).toHaveClass(/q-role-safety/);
  await expect(leakCard.locator('.nh-tile-value')).toHaveText('Leak');
  await expect(leakCard.locator('.q-state-dot')).toHaveClass(/is-danger/);
  await expect(leakCard.locator('.q-alert-action')).toHaveCount(0);
  expect(
    await leakCard.locator('.nh-tile-value-text').evaluate((element) => element.scrollWidth <= element.clientWidth + 1)
  ).toBe(true);
  await leakCard.locator('.nh-tile-body').click();
  await expect(page.getByRole('dialog', { name: 'Water leak', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('dialog')).toHaveCount(0);
  const smokeCard = living.locator('.q-card[data-home-quiet-card="quiet-smoke"]');
  await expect(smokeCard.locator('.nh-tile-value')).toHaveText('Clear');

  // Tall ring cards center their ring and size it with the other tall controls.
  const tallCard = living.locator('.q-card[data-home-quiet-card="quiet-tall-brightness"]');
  await expect(tallCard).toHaveClass(/q-role-tall/);
  const tallRing = tallCard.locator('.q-ring');
  await expect(tallRing).toBeVisible();
  const tallGeometry = await tallCard.evaluate((element) => {
    const cardBox = element.getBoundingClientRect();
    const ringBox = element.querySelector('.q-ring')!.getBoundingClientRect();
    return {
      ringSize: ringBox.width,
      centerDelta: Math.abs(ringBox.left + ringBox.width / 2 - (cardBox.left + cardBox.width / 2)),
    };
  });
  expect(tallGeometry.centerDelta).toBeLessThanOrEqual(1);
  expect(tallGeometry.ringSize).toBeGreaterThanOrEqual(31.5);

  // Stale readings use a neutral card + muted footer age; fresh cards have no footer.
  const staleCard = living.locator('.q-card[data-home-quiet-card="quiet-illuminance"]');
  await expect(staleCard).toHaveClass(/is-stale/);
  await expect(staleCard.locator('.q-foot')).toContainText('2 d');
  await expect(staleCard.locator('.q-head .q-age')).toHaveCount(0);
  await expect(powerCard.locator('.q-foot')).toHaveCount(0);
  await expect(staleCard.locator('.q-cue')).toHaveCount(0);
  await expect(staleCard.locator('.q-ring')).toHaveCount(0);
  const staleSurface = await staleCard.evaluate((element) => {
    const probe = document.createElement('span');
    probe.style.color = 'var(--nh-surface)';
    element.append(probe);
    const colour = getComputedStyle(probe).color;
    probe.remove();
    return colour;
  });
  await expect(staleCard).toHaveCSS('background-color', staleSurface);
  const staleBrightness = living.locator('.q-card[data-home-quiet-card="quiet-stale-brightness"]');
  await expect(staleBrightness).toHaveClass(/is-stale/);
  await expect(staleBrightness).toHaveClass(/q-role-wide/);
  await expect(staleBrightness.locator('.q-ring')).toHaveCount(0);
  const wideFooter = await staleBrightness.evaluate((element) => {
    const card = element.getBoundingClientRect();
    const foot = element.querySelector('.q-foot')!.getBoundingClientRect();
    const row = element.querySelector('.q-row')!.getBoundingClientRect();
    return {
      left: foot.left - card.left,
      bottom: card.bottom - foot.bottom,
      belowRow: foot.top >= row.bottom - 1,
    };
  });
  expect(wideFooter.left).toBeLessThanOrEqual(20);
  expect(wideFooter.bottom).toBeLessThanOrEqual(20);
  expect(wideFooter.belowRow).toBe(true);
  const stalePower = living.locator('.q-card[data-home-quiet-card="quiet-stale-power"]');
  await expect(stalePower).toHaveClass(/is-stale/);
  await expect(stalePower.locator('.q-chart')).toBeVisible();
  await expect(stalePower.locator('.q-foot')).toContainText('8 h');
  const chartFooterBox = await stalePower.evaluate((element) => {
    const card = element.getBoundingClientRect();
    const foot = element.querySelector('.q-foot')!.getBoundingClientRect();
    const chart = element.querySelector('.q-chart')!.getBoundingClientRect();
    return {
      left: foot.left - card.left,
      bottom: card.bottom - foot.bottom,
      belowChart: foot.top >= chart.bottom - 1,
    };
  });
  expect(chartFooterBox.left).toBeLessThanOrEqual(20);
  expect(chartFooterBox.bottom).toBeLessThanOrEqual(20);
  expect(chartFooterBox.belowChart).toBe(true);
  const oldStalePower = living.locator('.q-card[data-home-quiet-card="quiet-old-stale-power"]');
  await expect(oldStalePower.locator('.q-foot')).toContainText('2 d');
  await expect(oldStalePower.locator('.q-chart')).toBeVisible();
  const offlinePower = living.locator('.q-card[data-home-quiet-card="quiet-offline-power"]');
  await expect(offlinePower.locator('.nh-tile-value')).toHaveText('Offline');
  await expect(offlinePower.locator('.q-chart')).toHaveCount(0);
  expect(historyRequests).toHaveLength(7);
  await expect(page.locator('.nh-home .q-stale-badge, .nh-home .q-section-hint')).toHaveCount(0);
  await page.screenshot({ path: info.outputPath('home-quiet-option-1.png'), fullPage: true });

  // Phone Home keeps the two-column grid and now renders the same bounded sparklines.
  historyRequests.length = 0;
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto(ui.home.path);
  await expect(living.locator('.q-card')).toHaveCount(12);
  await expect(attic.locator('.q-card')).toHaveCount(6);
  expect(
    await living.locator('.q-grid').evaluate((element) => getComputedStyle(element).gridTemplateColumns.split(' ').length)
  ).toBe(2);
  await expect(page.locator('.q-chart')).toHaveCount(7);
  await expect.poll(() => historyRequests.length).toBe(7);
  await expect(living.locator('[data-home-quiet-card="quiet-power"] .q-chart')).toBeVisible();
  await expect(living.locator('[data-home-quiet-card="quiet-offline-power"] .q-chart')).toHaveCount(0);
  await expect(living.locator('[data-home-quiet-card="quiet-brightness"] .q-ring')).toBeVisible();
  await expect(living.locator('[data-home-quiet-card="quiet-stale-brightness"] .q-ring')).toHaveCount(0);
  await expect(living.locator('.q-card[data-home-quiet-card="quiet-illuminance"] .q-foot')).toContainText('2 d');
  await expect(living.locator('.q-card[data-home-quiet-card="quiet-power"] .q-foot')).toHaveCount(0);
  await expect(living.locator('[data-home-quiet-card="quiet-stale-brightness"] .q-foot')).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await living.locator('.q-section-head').click();
  await expect(page.locator('.q-focus [data-home-quiet-card="quiet-stale-brightness"] .q-foot')).toBeVisible();
  await page.getByRole('button', { name: 'All rooms', exact: true }).click();
  await page.setViewportSize({ width: 1440, height: 950 });
  await page.goto(ui.home.path);
  await expect(living.locator('.q-card')).toHaveCount(12);

  // The separate focus icon button is gone; the header itself opens Focus with pointer/keyboard.
  await expect(page.locator('.nh-home .q-focus-btn')).toHaveCount(0);
  await living.locator('.q-section-head').click();
  await expect(page).toHaveURL(/focus=quiet-living/);
  await expect(page.locator('.q-focus-title h1')).toHaveText('Living room');
  await page.getByRole('button', { name: 'All rooms', exact: true }).click();
  await expect(attic).toBeVisible();
  const atticTrigger = attic.locator('.q-section-trigger');
  await expect(atticTrigger).toHaveAttribute('aria-label', 'Focus Attic room');
  await atticTrigger.focus();
  await expect(atticTrigger).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/focus=quiet-attic/);
  await expect(page.locator('.q-focus-title h1')).toHaveText('Attic room');

});

test('individual integration cards move naturally between areas and Home with shared panel visibility', { tag: '@responsive' }, async ({
  page,
}, info) => {
  // Theme and width sweeps are the point of this geometry check; keep the longer budget.
  test.slow();
  const errors: Error[] = [];
  page.on('pageerror', (error) => errors.push(error));
  await mixedHomeFixture(page);
  await expect(ui.home.groupTitles(page)).toHaveText(['Living room', 'Garden']);
  await ui.home.editLayout(page);
  await ui.home.area(page, 'Living room').getByRole('button', { name: 'Add tiles' }).click();
  await selectHomeSource(page, 'Test light');
  await page.getByRole('checkbox', { name: /^State/ }).check();
  await page.getByRole('button', { name: 'Add 1 tile', exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await ui.home.area(page, 'Living room').getByRole('button', { name: 'Add tiles' }).click();
  await selectHomeSource(page, 'Integrations');
  await expect(page.getByRole('radio')).toHaveCount(0);
  await expect(page.getByRole('checkbox', { name: /^Blue bin/ })).toHaveCount(1);
  await expect(page.getByRole('checkbox', { name: /complete schedule/ })).toHaveCount(0);
  await page.getByRole('checkbox', { name: /^Blue bin/ }).check();
  await page.getByRole('button', { name: 'Add 1 tile', exact: true }).click();
  const tile = page.locator('.qi-card[data-source-kind="waste_service"]').filter({ hasText: 'Blue bin' });
  await expect(tile).toHaveCount(1);
  const id = await tile.getAttribute('data-home-card');
  const placement = page.locator(`[data-card-id="${id}"]`);
  await placement.getByRole('button', { name: 'Move card', exact: true }).focus();
  await page.keyboard.press('Enter');
  await page.getByRole('combobox', { name: 'Place card' }).selectOption({ label: 'Garden' });
  await page.getByRole('button', { name: 'Save placement' }).click();
  await expect(ui.home.area(page, 'Garden').locator(`[data-card-id="${id}"]`)).toBeVisible();
  await placement.hover();
  await placement.getByRole('button', { name: 'Move card', exact: true }).click();
  await page.getByRole('combobox', { name: 'Place card' }).selectOption({ label: 'Directly on Home' });
  await page.getByRole('checkbox', { name: 'Show this card in panel mode' }).uncheck();
  await page.getByRole('button', { name: 'Save placement' }).click();
  await expect(page.locator('.nh-home-block:not(.is-area)').locator(`[data-card-id="${id}"]`)).toBeVisible();
  await page.getByRole('button', { name: 'Add cards to Home' }).click();
  await selectHomeSource(page, 'Integrations');
  await page.getByRole('checkbox', { name: /^Blue bin/ }).check();
  await page.getByRole('button', { name: 'Add 1 tile', exact: true }).click();
  await expect(page.locator('.nh-home-block:not(.is-area)')).toHaveCount(2);
  const downloading = page.waitForEvent('download');
  await page.getByRole('button', { name: 'Export', exact: true }).click();
  const exported = JSON.parse(await readFile((await (await downloading).path())!, 'utf8'));
  expect(exported.format).toBe('nodeherder.home/v1');
  expect(exported.layout.blocks.flatMap((block: { cards: unknown[] }) => block.cards)).toHaveLength(3);
  expect(JSON.stringify(exported)).not.toContain('p:synthetic');
  expect(JSON.stringify(exported)).not.toContain('checked_at');
  await page.locator('.nh-home input[type=file]').setInputFiles({
    name: 'home-layout.json',
    mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify(exported)),
  });
  await page.getByRole('dialog').getByRole('button', { name: 'Import', exact: true }).click();
  await expect(page.getByRole('dialog')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Done', exact: true })).toBeEnabled();
  await checkHomeGeometry(page);
  await page.screenshot({ path: info.outputPath('home-mixed-edit.png'), fullPage: true });
  await ui.home.done(page);
  await page.reload();
  await expect(page.locator(`[data-card-id="${id}"]`)).toBeVisible();
  await checkHomeGeometry(page);
  await page.screenshot({ path: info.outputPath('home-mixed.png'), fullPage: true });
  // Legacy summary placement (accepted earlier, but no longer offered by the picker) still opens
  // Panel's detailed integration card with all three rows.
  await showThreeServiceSchedule(page);
  const panelLayout = (await (await page.request.get(`${AUTOMATION_HUB_API}/home/layout`)).json()).data;
  const binInstance = ((await (await page.request.get(`${AUTOMATION_HUB_API}/integrations/instances`)).json()).data as ConnectionInstance[]).find(
    (instance) => instance.resources[0]?.contract_version === 'waste_schedule/v1'
  )!;
  const standaloneBlocks = panelLayout.blocks.filter((block: { kind: string }) => block.kind === 'card');
  const panelBlock = standaloneBlocks[standaloneBlocks.length - 1];
  panelBlock.cards = [{
    id: panelBlock.cards[0].id,
    kind: 'waste_summary',
    panel: true,
    instance_id: binInstance.id,
    resource_id: binInstance.resources[0].resource_id,
  }];
  const panelSaved = await page.request.put(`${AUTOMATION_HUB_API}/home/layout`, {
    headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': panelLayout.etag },
    data: panelLayout,
  });
  expect(panelSaved.status()).toBe(200);
  await page.reload();
  await expect(page.locator('.qi-card[data-source-kind="waste_summary"]')).toBeVisible();
  await page.getByRole('main').getByRole('link', { name: 'Panel mode', exact: true }).click();
  await expect(ui.panel.roomTabs(page)).toHaveCount(2);
  await expect(ui.panel.roomTabs(page)).toHaveText(['Living room', 'Bin collections']);
  await ui.panel.roomTabs(page).nth(1).click();
  await expect(page.locator('.nh-integration-tile')).toHaveCount(1);
  await expect(page.locator('.nh-integration-rows li')).toHaveCount(3);
  await checkHomeGeometry(page, true);
  await page.screenshot({ path: info.outputPath('panel-integration.png'), fullPage: true });
  if (info.project.name === 'desktop') {
    const original = page.viewportSize()!;
    await page.setViewportSize({ width: 1680, height: 900 });
    await settleHomeView(page);
    await page.screenshot({ path: info.outputPath('panel-integration-wide.png'), fullPage: true });
    await page.setViewportSize(original);
    await settleHomeView(page);
  }
  await page.locator('.nh-integration-tile').getByRole('link', { name: 'Bin collections', exact: true }).click();
  await page.getByRole('link', { name: 'Setup', exact: true }).click();
  await page.getByRole('link', { name: 'Panel', exact: true }).click();
  await expect(page).toHaveURL(/\/panel$/);
  await expect(ui.panel.roomTabs(page).nth(1)).toHaveAttribute('aria-selected', 'true');
  await ui.panel.exit(page).click();
  await ui.home.editLayout(page);
  await page.getByRole('button', { name: 'Edit section Garden', exact: true }).click();
  await page.getByRole('textbox', { name: 'Section name', exact: true }).fill('Outside');
  await page.getByRole('button', { name: 'Save changes', exact: true }).click();
  await expect(ui.home.groupTitles(page)).toHaveText(['Living room', 'Outside']);
  await page.getByRole('button', { name: 'Delete Outside', exact: true }).click();
  await page.getByRole('button', { name: 'Delete section', exact: true }).click();
  await expect(ui.home.groupTitles(page)).toHaveText(['Living room']);
  expect(errors).toEqual([]);
});

test('integration picker allows selecting multiple integration cards with checkboxes', { tag: '@responsive' }, async ({ page }) => {
  await mixedHomeFixture(page);
  await page.goto('/integrations');
  await ui.integrations.setup(page, 'Weather', 'Open-Meteo');
  await page.getByRole('textbox', { name: 'Town or postcode' }).fill('Bristol');
  await page.getByRole('button', { name: 'Find location' }).click();
  await page.getByRole('combobox', { name: 'Choose your location' }).selectOption({ label: 'Bristol' });
  await page.getByRole('button', { name: 'Save integration', exact: true }).click();
  await page.goto(ui.home.path);
  await expect(page.getByRole('button', { name: 'Edit layout' })).toBeEnabled();
  await ui.home.editLayout(page);
  await page.getByRole('button', { name: 'Add tiles', exact: true }).first().click();
  await selectHomeSource(page, 'Integrations');
  const checks = page.getByRole('checkbox');
  await expect(checks).toHaveCount(5);
  await expect(page.getByRole('checkbox', { name: /^Blue bin/ })).toHaveCount(1);
  await expect(page.getByRole('checkbox', { name: /^Rain chance/ })).toHaveCount(1);
  await page.getByRole('checkbox', { name: /^Blue bin/ }).check();
  await page.getByRole('checkbox', { name: /^Weather/ }).check();
  await page.getByRole('checkbox', { name: /^Rain chance/ }).check();
  await expect(page.getByRole('button', { name: 'Add 3 tiles', exact: true })).toBeEnabled();
  await page.getByRole('button', { name: 'Add 3 tiles', exact: true }).click();
  const tiles = page.locator('.qi-card');
  await expect(tiles).toHaveCount(3);
  await expect(page.locator('.qi-card[data-source-kind="weather"] .qi-value')).toHaveText(/14°/);
  await expect(page.locator('.qi-card[data-source-kind="weather_rain"] .qi-value')).toHaveText(/\d+%/);
  await expect(page.locator('.qi-card[data-source-kind="waste_service"] .qi-value')).toHaveText(/\S/);
  await expect(page.locator('.qi-card .qi-foot')).toHaveCount(0);
});

test('split integration readings are compact linked tiles in sections and Focus', { tag: '@responsive' }, async ({ page }, info) => {
  await mixedHomeFixture(page);
  await page.goto('/integrations');
  await ui.integrations.setup(page, 'Weather', 'Open-Meteo');
  await page.getByRole('textbox', { name: 'Town or postcode' }).fill('Bristol');
  await page.getByRole('button', { name: 'Find location' }).click();
  await page.getByRole('combobox', { name: 'Choose your location' }).selectOption({ label: 'Bristol' });
  await page.getByRole('button', { name: 'Save integration', exact: true }).click();
  await page.goto(ui.home.path);
  await ui.home.editLayout(page);
  await page.getByRole('button', { name: 'Add tiles', exact: true }).first().click();
  await selectHomeSource(page, 'Integrations');
  await page.getByRole('checkbox', { name: /^Blue bin/ }).check();
  await page.getByRole('checkbox', { name: /^Weather/ }).check();
  await page.getByRole('checkbox', { name: /^High \/ Low/ }).check();
  await page.getByRole('checkbox', { name: /^Rain chance/ }).check();
  await page.getByRole('checkbox', { name: /^UV max/ }).check();
  await page.getByRole('button', { name: 'Add 5 tiles', exact: true }).click();
  await ui.home.done(page);

  const living = ui.home.area(page, 'Living room');
  const tiles = living.locator('.qi-card');
  await expect(tiles).toHaveCount(5);
  await expect(living.locator('.qi-card[data-source-kind="weather"]')).toContainText('Weather');
  await expect(living.locator('.qi-card[data-source-kind="weather"]')).toContainText('14°');
  await expect(living.locator('.qi-card[data-source-kind="weather_high_low"]')).toContainText('High / Low');
  await expect(living.locator('.qi-card[data-source-kind="weather_rain"]')).toContainText('Rain chance');
  await expect(living.locator('.qi-card[data-source-kind="weather_uv"]')).toContainText('UV max');
  await expect(living.locator('.qi-card[data-source-kind="waste_service"]')).toContainText('Blue bin');
  await page.screenshot({ path: info.outputPath('home-integration-tiles.png'), fullPage: true });
  // Compact tiles: four data tiles share the row; only alert tiles may carry a one-line footer.
  const geometry = await living.locator('.qi-card').evaluateAll((nodes) =>
    nodes.map((node) => ({
      height: Math.round(node.getBoundingClientRect().height),
      width: Math.round(node.getBoundingClientRect().width),
      text: node.textContent ?? '',
      foot: node.querySelectorAll('.qi-foot').length,
    }))
  );
  expect(new Set(geometry.map((tile) => tile.height)).size).toBe(1);
  expect(geometry.every((tile) => tile.height >= 86 && tile.height <= 92)).toBe(true);
  expect(new Set(geometry.map((tile) => tile.width)).size).toBe(1);
  expect(geometry.every((tile) => tile.foot === 0)).toBe(true);
  expect(geometry.every((tile) => !tile.text.includes('Bristol') && !tile.text.includes('Forecast'))).toBe(true);
  await living.locator('.qi-card[data-source-kind="weather"] .qi-link').click();
  await expect(page).toHaveURL(/\/integrations\/[^/?#]+.*#results/);
  await expect(page.getByRole('heading', { name: 'Weather', exact: true })).toBeVisible();

  await page.goto(ui.home.path);
  await page.getByRole('button', { name: 'Focus Living room', exact: true }).click();
  const focusTiles = page.locator('.q-focus .qi-card');
  await expect(focusTiles).toHaveCount(5);
  const focusWidths = await focusTiles.evaluateAll((nodes) => nodes.map((node) => Math.round(node.getBoundingClientRect().width)));
  expect(new Set(focusWidths).size).toBe(1);
  const gridWidth = await page.locator('.q-focus .q-grid').evaluate((element) => element.getBoundingClientRect().width);
  expect(focusWidths[0]).toBeLessThan(Math.round(gridWidth / 2));

  await page.goto(ui.home.path);
  await ui.home.editLayout(page);
  await living.locator('.qi-card[data-source-kind="weather"]').click();
  await expect(page).toHaveURL(/\/groupdashboard$/);
  await expect(living.locator('.qi-card')).toHaveCount(5);
  await page.getByRole('button', { name: 'Remove UV max from Home', exact: true }).click();
  await expect(living.locator('.qi-card[data-source-kind="weather_uv"]')).toHaveCount(0);
  await expect(living.locator('.qi-card')).toHaveCount(4);
  await ui.home.done(page);
  await page.reload();
  await expect(ui.home.area(page, 'Living room').locator('.qi-card')).toHaveCount(4);
});

test('legacy and status integration references render compact tiles with alert footer', { tag: '@responsive' }, async ({ page }) => {
  const instances: ConnectionInstance[] = await Promise.all(
    [
      ['weather-legacy', 'Weather legacy', 'weather/open_meteo', 'weather'],
      ['air-legacy', 'Air legacy', 'air_quality/open_meteo', 'airquality'],
      ['alerts-legacy', 'Alerts legacy', 'alerts/met_office', 'alerts'],
      ['fuel-legacy', 'Fuel legacy', 'fuel_prices/fuel_finder', 'fuel'],
    ].map(async ([id, name, provider, fixtureName]) => ({
      id,
      name,
      provider_key: provider,
      revision: 1,
      etag: '"synthetic-1"',
      enabled: true,
      status: 'ready',
      postcode: '',
      credential_slots: [],
      runs: [],
      credential_configured: false,
      resources: [{ ...(await integrationFixture(fixtureName)), instance_id: id }],
      schedule: null,
      last_error: null,
      updated_at: '2026-10-29T14:05:00Z',
    }))
  );
  const layout = {
    version: 1,
    revision: 1,
    etag: '"synthetic-home"',
    blocks: [
      {
        id: 'services',
        kind: 'group',
        name: 'Services',
        cards: [
          { id: 'weather', kind: 'weather', panel: true, instance_id: 'weather-legacy', resource_id: 'weather-resource' },
          { id: 'air', kind: 'air_quality', panel: true, instance_id: 'air-legacy', resource_id: 'air-quality-resource' },
          { id: 'pm25', kind: 'air_quality_pm25', panel: true, instance_id: 'air-legacy', resource_id: 'air-quality-resource' },
          { id: 'alerts', kind: 'weather_alerts', panel: true, instance_id: 'alerts-legacy', resource_id: 'alerts-resource' },
          { id: 'fuel', kind: 'fuel_prices', panel: true, instance_id: 'fuel-legacy', resource_id: 'fuel-resource' },
        ],
      },
    ],
  };
  await signIn(page, ui.home.path);
  await page.route('**/api/home/layout', async (route) => {
    if (route.request().method() !== 'GET') return route.continue();
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: layout, error: null }) });
  });
  await page.route('**/api/integrations/instances', async (route) => {
    if (route.request().method() !== 'GET') return route.continue();
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: instances, error: null }) });
  });
  await page.reload();

  const services = ui.home.area(page, 'Services');
  const tiles = services.locator('.qi-card');
  await expect(tiles).toHaveCount(5);
  await expect(services.locator('.qi-card[data-source-kind="weather"]')).toContainText('14°');
  await expect(services.locator('.qi-card[data-source-kind="weather"]')).toContainText('Partly cloudy');
  await expect(services.locator('.qi-card[data-source-kind="air_quality"]')).toContainText('25');
  await expect(services.locator('.qi-card[data-source-kind="air_quality"] .qi-tag')).toHaveText('Fair');
  await expect(services.locator('.qi-card[data-source-kind="air_quality_pm25"]')).toContainText('12 µg/m³');
  await expect(services.locator('.qi-card[data-source-kind="weather_alerts"]')).toContainText('1 active');
  await expect(services.locator('.qi-card[data-source-kind="weather_alerts"] .qi-tag')).toHaveText('Severe · Amber');
  await expect(services.locator('.qi-card[data-source-kind="weather_alerts"] .qi-foot')).toContainText('Wind · until');
  await expect(services.locator('.qi-card[data-source-kind="fuel_prices"]')).toContainText('143p/l');
  await expect(services.locator('.qi-card[data-source-kind="fuel_prices"]')).toContainText('E10');
  // Only the alert tile uses the footer path; all tiles remain one compact row height.
  await expect(services.locator('.qi-card.has-foot')).toHaveCount(1);
  const geometry = await tiles.evaluateAll((nodes) =>
    nodes.map((node) => ({
      height: Math.round(node.getBoundingClientRect().height),
      text: node.textContent ?? '',
    }))
  );
  expect(new Set(geometry.map((tile) => tile.height)).size).toBe(1);
  expect(geometry.every((tile) => !tile.text.includes('Strong winds') && !tile.text.includes('A deep area'))).toBe(true);
  await expect(services.locator('.qi-card[data-source-kind="weather"] .qi-link')).toHaveAttribute(
    'aria-label',
    /Weather · 14° · Partly cloudy/
  );
});

test('a failed area reorder restores accepted order and exposes recovery without automatic retry', async ({ page }) => {
  await signIn(page, ui.home.path);
  await expect(page.getByRole('button', { name: 'Edit layout' })).toBeEnabled();
  const before = await ui.home.groupTitles(page).allTextContents();
  await ui.home.editLayout(page);
  let writes = 0;
  await page.route('**/api/home/layout', async (route) => {
    if (route.request().method() !== 'PUT') return route.continue();
    writes++;
    await route.fulfill({
      status: 409,
      contentType: 'application/json',
      body: JSON.stringify({
        data: null,
        error: {
          code: 'revision_conflict',
          message: 'Home changed in another session. Reload the layout and try again.',
        },
      }),
    });
  });
  await ui.home.moveLater(page, before[0]).click();
  await expect(page.getByRole('alert')).toContainText('Home changed in another session');
  await expect(ui.home.groupTitles(page)).toHaveText(before);
  expect(writes).toBe(1);
  await expect(page.getByRole('button', { name: 'Reload layout' })).toBeEnabled();
});

test('a standalone card has a visible handle that reorders and saves its position', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await mixedHomeFixture(page);
  const instances = (await (await page.request.get(`${AUTOMATION_HUB_API}/integrations/instances`)).json()).data;
  const current = (await (await page.request.get(`${AUTOMATION_HUB_API}/home/layout`)).json()).data;
  const instance = instances[0];
  const saved = await page.request.put(`${AUTOMATION_HUB_API}/home/layout`, {
    headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': current.etag },
    data: { ...current, blocks: [...current.blocks, {
      id: 'standalone-bins', kind: 'card', name: '', cards: [{
        id: 'bins-summary', kind: 'waste_summary', panel: true,
        instance_id: instance.id, resource_id: instance.resources[0].resource_id,
      }],
    }] },
  });
  expect(saved.status()).toBe(200);
  await page.reload();
  await ui.home.editLayout(page);
  const block = page.locator('[data-home-block="standalone-bins"]');
  for (const theme of ['light', 'dark']) {
    const toggle = page.getByRole('button', { name: `Switch to ${theme} mode`, exact: true });
    if (await toggle.count()) await toggle.click();
    const appearance = await page.evaluate(() => {
      const area = document.querySelector<HTMLElement>('[data-area="Living room"]')!;
      const standalone = document.querySelector<HTMLElement>('[data-home-block="standalone-bins"] .nh-home-edit-surface')!;
      const style = (element: HTMLElement) => ({
        color: getComputedStyle(element.querySelector('h2')!).color,
        background: getComputedStyle(element).backgroundColor,
        outline: getComputedStyle(element).outlineColor,
      });
      return [style(area), style(standalone)];
    });
    expect(appearance[0]).toEqual(appearance[1]);
  }
  await expect(block.getByRole('button', { name: 'Delete Bin collections', exact: true })).toBeVisible();
  const handle = block.getByRole('button', { name: 'Drag Bin collections card', exact: true });
  await expect(handle).toBeVisible();
  await block.locator('[data-card-id="bins-summary"]').hover();
  await expect(block.getByRole('button', { name: 'Move card', exact: true })).toBeVisible();
  const from = (await handle.boundingBox())!;
  const card = (await block.locator('[data-card-id="bins-summary"]').boundingBox())!;
  expect(from.y + from.height).toBeLessThanOrEqual(card.y + 1);
  const target = (await ui.home.area(page, 'Living room').boundingBox())!;
  const saving = page.waitForRequest((request) => request.url().endsWith('/api/home/layout') && request.method() === 'PUT');
  await dragBetween(page,
    { x: from.x + from.width / 2, y: from.y + from.height / 2 },
    { x: target.x + target.width * 0.25, y: target.y + 16 });
  const savedOrder = (await saving).postDataJSON().blocks.map((item: { id: string }) => item.id);
  expect(savedOrder.indexOf('standalone-bins')).toBeLessThan(2);
  await expect(page.getByRole('button', { name: 'Done', exact: true })).toBeEnabled();
  await page.reload();
  await expect(page.locator('.nh-home-block')).toHaveCount(savedOrder.length);
  expect(await page.locator('.nh-home-block').evaluateAll((nodes) => nodes.map((node) => node.getAttribute('data-home-block')))).toEqual(savedOrder);
  await ui.home.editLayout(page);
  const earlier = block.getByRole('button', { name: 'Move Bin collections earlier', exact: true });
  if (await earlier.isEnabled()) {
    await earlier.click();
    await expect(page.locator('.nh-home-block').first()).toHaveAttribute('data-home-block', 'standalone-bins');
  }
  await expect(page.getByRole('button', { name: 'Done', exact: true })).toBeEnabled();
  const areaHandle = ui.home.dragHandle(page, 'Garden');
  const areaFrom = (await areaHandle.boundingBox())!;
  const firstBlock = (await page.locator('.nh-home-block').first().boundingBox())!;
  const areaSaving = page.waitForRequest((request) => request.url().endsWith('/api/home/layout') && request.method() === 'PUT');
  await dragBetween(page,
    { x: areaFrom.x + areaFrom.width / 2, y: areaFrom.y + areaFrom.height / 2 },
    { x: firstBlock.x + firstBlock.width * 0.25, y: firstBlock.y + 16 });
  const reordered = (await areaSaving).postDataJSON().blocks.map((item: { id: string }) => item.id);
  expect(reordered.indexOf('browser-area-1')).toBeLessThan(2);
  await expect(page.getByRole('button', { name: 'Done', exact: true })).toBeEnabled();
  await page.reload();
  await expect(page.locator('.nh-home-block')).toHaveCount(reordered.length);
  expect(await page.locator('.nh-home-block').evaluateAll((nodes) => nodes.map((node) => node.getAttribute('data-home-block')))).toEqual(reordered);
  await ui.home.editLayout(page);
  await block.getByRole('button', { name: 'Delete Bin collections', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Cancel', exact: true }).click();
  await expect(block).toBeVisible();
  await block.getByRole('button', { name: 'Delete Bin collections', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete card', exact: true }).click();
  await expect(block).toHaveCount(0);
  await page.reload();
  await expect(block).toHaveCount(0);
  expect((await (await page.request.get(`${AUTOMATION_HUB_API}/integrations/instances`)).json()).data).toHaveLength(1);
});

test('dragging a card between groups saves one atomic placement change', async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1440, height: 1000 });
  await signIn(page, ui.home.path);
  await expect(page.getByRole('button', { name: 'Edit layout' })).toBeEnabled();
  const original = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
  const names = await ui.home.groupTitles(page).allTextContents();
  await ui.home.editLayout(page);
  const source = ui.home.area(page, names[0]);
  const target = ui.home.area(page, names[1]);
  const card = source.locator('.nh-home-card').first();
  const id = await card.getAttribute('data-card-id');
  await card.hover();
  const handle = card.getByRole('button', { name: 'Drag card', exact: true });
  await handle.scrollIntoViewIfNeeded();
  const from = (await handle.boundingBox())!;
  const to = (await target.locator('.nh-home-card').first().boundingBox())!;
  let writes = 0;
  page.on('request', (request) => {
    if (request.url().endsWith('/api/home/layout') && request.method() === 'PUT') writes++;
  });
  try {
    await dragBetween(
      page,
      { x: from.x + from.width / 2, y: from.y + from.height / 2 },
      { x: to.x + to.width / 2, y: to.y + to.height / 2 },
      20,
      // Device tile bodies are disabled during editing. Release over the actual disabled
      // control: Chromium otherwise suppresses mouseup and strands Sortable's fallback drag.
      async () => {
        const ghost = target.locator(`[data-card-id="${id}"].is-ghost`);
        await expect(ghost).toHaveCount(1);
        if (testInfo.project.name !== 'desktop') return;
        const body = ghost.locator('button.nh-tile-body');
        await expect(body).toBeDisabled();
        const box = (await body.boundingBox())!;
        await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
      }
    );
    await expect(target.locator(`[data-card-id="${id}"]`)).toBeVisible();
    await expect(source.locator(`[data-card-id="${id}"]`)).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Done', exact: true })).toBeEnabled();
    expect(writes).toBe(1);
    await page.reload();
    await expect(target.locator(`[data-card-id="${id}"]`)).toBeVisible();
  } finally {
    const current = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
    expect(
      (
        await page.request.put(`${HUB_API}/home/layout`, {
          headers: { 'Origin': APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': current.etag },
          data: { ...original, etag: current.etag },
        })
      ).status()
    ).toBe(200);
  }
});

// Spec 007 US-02: dashboards must render hub groups and switch devices with the same command.
test('Home lenses keep one page and keep the lens and layout in the URL', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  await page.getByRole('tab', { name: /All devices/ }).click();
  await expect(page).toHaveURL(/\/groupdashboard\?lens=devices$/);
  await page.getByRole('button', { name: 'Table', exact: true }).click();
  await expect(page).toHaveURL(/layout=table/);
  await page.reload();
  await expect(page.getByRole('button', { name: 'Table', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('tbody tr')).toHaveCount(MOCK.deviceCount);
  await page.getByRole('tab', { name: /Needs a look/ }).click();
  await expect(page).toHaveURL(/\/groupdashboard\?lens=attention$/);
  await expect(page.locator('.nh-pulse')).toHaveCount(0);
  await expect(page.getByRole('heading', { level: 1 })).toHaveCount(1);
});

test.describe('home dashboard', () => {
  test('shows all dashboard groups', async ({ page }) => {
    await signIn(page, ui.home.path);
    await expect(ui.home.groupTitles(page)).toHaveCount(MOCK.groups.length);
  });

  test('switching a light sends deviceSetValue for its state expose', { tag: '@smoke' }, async ({ page, ws }) => {
    await signIn(page, ui.home.path);
    await expect(page.locator('.nh-conn:not([aria-hidden="true"]).is-connected')).toBeVisible();
    // Bring the fixture's light online with an explicit report instead of waiting for a timer.
    await pushDeviceUpdate(page, MOCK.livingRoomLight.id, { state: 'ON' }, { availability: 'online' });
    await ws.waitForReceived('deviceUpdated', (p) => p.id === MOCK.livingRoomLight.id);
    const tile = ui.home.tile(page, 'Test Area 1', 'Brightness');
    await ui.home.toggleControl(tile).click();
    const frame = await ws.waitForSent('deviceSetValue');
    expect(frame.payload).toMatchObject({ id: MOCK.livingRoomLight.id, name: 'state' });
    expect(['ON', 'OFF']).toContain(frame.payload.value);
  });

  // Spec 007 US-06 (AC-19…AC-22): areas can be rearranged and the order is saved on the hub.
  test('arrow buttons move an area and save its new position', async ({ page }) => {
    await signIn(page, ui.home.path);
    const titles = ui.home.groupTitles(page);
    await expect(titles).toHaveCount(MOCK.groups.length);
    const before = await titles.allTextContents();
    await ui.home.editLayout(page);
    const saving = page.waitForRequest(
      (request) => request.url().endsWith('/api/home/layout') && request.method() === 'PUT'
    );
    await ui.home.moveLater(page, before[0]).click();
    await expect(titles).toHaveText([before[1], before[0], ...before.slice(2)]);
    const saved = (await saving).postDataJSON();
    expect(saved.blocks[1].name).toBe(before[0]);
    // put it back so other specs see the original order
    await page.getByRole('button', { name: `Move ${before[0]} earlier` }).click();
    await expect(titles).toHaveText(before);
    await ui.home.done(page);
  });

  test('dragging an area by its handle reorders and saves', { tag: '@responsive' }, async ({ page }) => {
    await signIn(page, ui.home.path);
    // Keep both areas short on a phone while retaining a real card in the drag preview.
    const original = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
    const compact = await page.request.put(`${HUB_API}/home/layout`, {
      headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': original.etag },
      data: {
        ...original,
        blocks: original.blocks.map((block: { cards: unknown[] }) => ({ ...block, cards: block.cards.slice(0, 1) })),
      },
    });
    expect(compact.status()).toBe(200);
    try {
      await page.reload();
      const titles = ui.home.groupTitles(page);
      await expect(titles).toHaveCount(MOCK.groups.length);
      // The compact PUT can trigger a normalising save; dragging is disabled while it runs.
      await expect(page.getByText('Saving Home layout')).toHaveCount(0);
      const before = await titles.allTextContents();
      await ui.home.editLayout(page);
      const handle = ui.home.dragHandle(page, before[0]);
      const target = ui.home.area(page, before[1]);
      await expect(handle).toBeEnabled();
      await expect(page.getByText('Saving Home layout')).toHaveCount(0);
      await handle.evaluate((element) => element.scrollIntoView({ block: 'start' }));
      const from = (await handle.boundingBox())!;
      const to = (await target.boundingBox())!;
      const start = { x: from.x + from.width / 2, y: from.y + from.height / 2 };
      // Drop over the target's lower half so the dragged area lands after it.
      const end = { x: to.x + to.width * 0.5, y: to.y + to.height * 0.6 };
      const saving = page.waitForRequest(
        (request) => request.url().endsWith('/api/home/layout') && request.method() === 'PUT'
      );
      await dragBetween(page, start, end, 14, async () => {
        await expect(ui.home.area(page, before[0]).locator('.nh-tile').first()).toBeVisible();
      });
      await expect(titles.first()).toHaveText(before[1]);
      const saved = (await saving).postDataJSON();
      expect(saved.blocks[0].name).toBe(before[1]);
      await expect(page.getByRole('button', { name: 'Done', exact: true })).toBeEnabled();
    } finally {
      const latest = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
      const restored = await page.request.put(`${HUB_API}/home/layout`, {
        headers: { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': latest.etag },
        data: { ...original, revision: latest.revision, etag: latest.etag },
      });
      expect(restored.status()).toBe(200);
    }
  });

  // AC-27: live device reports must not close or clear an open source search/choice.
  test('an open source search in the tile picker survives live device reports', { tag: '@responsive' }, async ({ page, ws }) => {
    await signIn(page, ui.home.path);
    await expect(page.getByRole('button', { name: 'Edit layout' })).toBeEnabled();
    await ui.home.editLayout(page);
    await page.getByRole('button', { name: 'Add tiles', exact: true }).first().click();
    const dialog = page.getByRole('dialog', { name: /Add tiles to/ });
    const source = page.getByRole('combobox', { name: 'Device or integration' });
    const sourceList = page.getByRole('listbox', { name: 'Device or integration' });
    const emptyResults = page.getByText('No integration cards are available.', { exact: false });
    await expect(source).toHaveValue('');
    await expect(source).toHaveAttribute('placeholder', 'Choose a source');

    // The control padding/chevron also opens the picker; keyboard navigation skips nothing here.
    const control = page.locator('.nh-search-select-control');
    const box = (await control.boundingBox())!;
    await page.mouse.click(box.x + box.width - 10, box.y + box.height / 2);
    await expect(sourceList).toBeVisible();
    const labels = await page.locator('.nh-search-select-option-label').allTextContents();
    expect(labels.length).toBeGreaterThan(1);
    await expect(page.locator('.nh-search-select-option.is-active .nh-search-select-option-label')).toHaveText(labels[0]);
    await page.keyboard.press('ArrowDown');
    await expect(page.locator('.nh-search-select-option.is-active .nh-search-select-option-label')).toHaveText(labels[1]);
    await page.keyboard.press('End');
    await expect(page.locator('.nh-search-select-option.is-active .nh-search-select-option-label')).toHaveText(labels[labels.length - 1]);
    await page.keyboard.press('Home');
    await expect(page.locator('.nh-search-select-option.is-active .nh-search-select-option-label')).toHaveText(labels[0]);
    await page.keyboard.press('Escape');
    await expect(sourceList).toHaveCount(0);
    await expect(dialog).toBeVisible();

    // Clicking outside the picker closes only the list; clicking the control recovers.
    await source.click();
    await expect(sourceList).toBeVisible();
    await dialog.locator('.nh-dialog-head h2').click();
    await expect(sourceList).toHaveCount(0);
    await expect(dialog).toBeVisible();
    await source.click();
    await expect(sourceList).toBeVisible();

    // Tab leaves the combobox rather than walking into tabindex=-1 option buttons.
    await page.keyboard.press('Tab');
    await expect(sourceList).toHaveCount(0);
    await expect(page.locator('[role="option"]:focus')).toHaveCount(0);

    await source.click();
    await expect(source).toHaveAttribute('placeholder', 'Search devices and integrations');
    await source.fill('no-such-source');
    await expect(page.getByText('No matches for “no-such-source”.')).toBeVisible();
    await source.fill('integrations');
    await expect(page.getByRole('option')).toHaveCount(1);
    const integrationOption = page.getByRole('option', { name: 'Integrations', exact: true });
    await expect(integrationOption).toBeVisible();
    await pushDeviceUpdate(page, MOCK.livingRoomLight.id, { brightness: 42 });
    await ws.waitForReceived('deviceUpdated', (p) => p.id === MOCK.livingRoomLight.id);
    await expect(source).toHaveValue('integrations');
    await expect(integrationOption).toBeVisible();
    await page.keyboard.press('Enter');
    await expect(source).toHaveValue('Integrations');
    await expect(emptyResults).toBeVisible();
  });

  test('presence overview card renders with its own preview and links', { tag: '@responsive' }, async ({ page }) => {
    await page.route('**/api/hubstate', async (route) => {
      const response = await route.fetch();
      const body = await response.json();
      const light = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
      light.provider = 'esphome';
      const numeric = light.exposes.brightness ?? Object.values(light.exposes)[0];
      const binary = light.exposes.state ?? Object.values(light.exposes)[0];
      light.exposes.target_x = { ...numeric, name: 'target_x', unit: 'mm', data: 0, type: 'numeric' };
      light.exposes.target_y = { ...numeric, name: 'target_y', unit: 'mm', data: 1500, type: 'numeric' };
      light.exposes.target_active = { ...binary, name: 'target_active', data: true, type: 'binary' };
      await route.fulfill({ response, json: body });
    });
    await signIn(page, ui.home.path);
    const original = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
    const headers = { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': original.etag };
    const added = { ...original, blocks: [
      ...original.blocks,
      { id: 'overview-block', kind: 'card', name: '', cards: [{ id: 'overview-test', kind: 'presence_overview', panel: true }] },
    ] };
    try {
      expect((await page.request.put(`${HUB_API}/home/layout`, { headers, data: added })).status()).toBe(200);
      await page.goto(ui.home.path);
      const overview = page.locator('.nh-overview-card');
      await expect(overview).toBeVisible();
      await expect(overview.locator('.nh-overview-title')).toHaveCount(0);
      await expect(overview.locator('.nh-sensor-head')).toHaveCount(1);
      await expect(overview.locator('.nh-sensor-name')).toHaveText('Test Light 4');
      await expect(overview).toContainText('Test Light 4');
      await expect(overview).toContainText('Not derived');
      await expect(overview.getByRole('link', { name: 'Open live', exact: true })).toBeVisible();
      await expect(overview.getByRole('link', { name: 'History', exact: true })).toBeVisible();
      const sensorTile = overview.locator('.nh-sensor-panel');
      await expect(sensorTile).toBeVisible();
      const sensorTileBox = await sensorTile.boundingBox();
      expect(sensorTileBox!.height).toBeLessThan(100);
    } finally {
      const latest = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
      await page.request.put(`${HUB_API}/home/layout`, {
        headers: { ...headers, 'If-Match': latest.etag },
        data: { ...original, revision: latest.revision, etag: latest.etag },
      });
    }
  });

  test('presence overview lists every spatial sensor with one section header', { tag: '@responsive' }, async ({ page }) => {
    await page.route('**/api/hubstate', async (route) => {
      const response = await route.fetch();
      const body = await response.json();
      for (const id of [MOCK.livingRoomLight.id, MOCK.atticSocket.id]) {
        const device = body.devices.find((item: { id: string }) => item.id === id);
        if (!device?.exposes) continue;
        device.provider = 'mqtt';
        const base = Object.values(device.exposes)[0] as Record<string, unknown> | undefined;
        if (!base) continue;
        const entity = (name: string, type: string, unit: string, data: unknown) => ({
          ...base,
          name,
          description: name,
          unit,
          data,
          type,
          category: 'measurement',
          access_mode: 'read',
          attributes: { label: name },
          values: {},
        });
        device.exposes.target_x = entity('target_x', 'numeric', 'mm', 0);
        device.exposes.target_y = entity('target_y', 'numeric', 'mm', 1500);
        device.exposes.target_active = entity('target_active', 'binary', '', true);
      }
      await route.fulfill({ response, json: body });
    });
    await signIn(page, ui.home.path);
    const original = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
    const headers = { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': original.etag };
    const added = {
      ...original,
      blocks: [
        ...original.blocks,
        {
          id: 'overview-block',
          kind: 'card',
          name: '',
          cards: [{ id: 'overview-test', kind: 'presence_overview', panel: true }],
        },
      ],
    };
    try {
      expect((await page.request.put(`${HUB_API}/home/layout`, { headers, data: added })).status()).toBe(200);
      await page.goto(ui.home.path);
      const overview = page.locator('.nh-overview-card');
      await expect(overview.locator('.nh-overview-title strong')).toHaveText('Presence');
      await expect(overview.locator('.nh-overview-title .nh-muted')).toHaveText('2 sensors');
      await expect(overview.locator('.nh-sensor-head')).toHaveCount(2);
      await expect(overview).toContainText(MOCK.livingRoomLight.name);
      await expect(overview).toContainText(MOCK.atticSocket.name);
      const tiles = overview.locator('.nh-sensor-panel');
      await expect(tiles).toHaveCount(2);
      for (const tile of await tiles.all()) {
        const box = await tile.boundingBox();
        expect(box!.height).toBeLessThan(110);
      }
    } finally {
      const latest = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
      await page.request.put(`${HUB_API}/home/layout`, {
        headers: { ...headers, 'If-Match': latest.etag },
        data: { ...original, revision: latest.revision, etag: latest.etag },
      });
    }
  });

  test('presence card explains missing derived data and updates when it arrives', async ({ page }) => {
    const derivedId = `presence-${MOCK.livingRoomLight.id}`;
    await page.route('**/api/hubstate', async (route) => {
      const response = await route.fetch();
      const body = await response.json();
      const source = body.devices.find((device: { id: string }) => device.id === MOCK.livingRoomLight.id);
      source.availability = 'online';
      const entity = (name: string, type: string, data: unknown) => ({
        name,
        description: '',
        unit: '',
        data,
        type,
        category: 'measurement',
        access_mode: 'read',
        attributes: { label: name },
        values: {},
      });
      body.devices = body.devices.filter((device: { id: string }) => device.id !== derivedId);
      body.devices.push({
        id: derivedId,
        provider: 'presence',
        connection_type: 'derived',
        friendly_name: 'Test Light 3 (presence)',
        description: 'Derived presence',
        power_source: 'mains',
        availability: 'online',
        last_seen: new Date().toISOString(),
        properties: { source_device_id: MOCK.livingRoomLight.id, derived: true },
        exposes: {
          occupied: entity('occupied', 'binary', null),
          target_count: entity('target_count', 'numeric', null),
          last_zone: entity('last_zone', 'text', ''),
          empty_seconds: entity('empty_seconds', 'numeric', null),
        },
      });
      await route.fulfill({ response, json: body });
    });
    let sendUpdate: ((payload: unknown) => void) | undefined;
    await page.routeWebSocket(APP_WS_URL, (socket) => {
      sendUpdate = (payload) => socket.send(JSON.stringify({ type: 'deviceUpdated', payload }));
      socket.onMessage(() => {});
    });
    await signIn(page, ui.home.path);
    const original = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
    const headers = { Origin: APP_ORIGIN, 'X-NodeHerder-Request': '1', 'If-Match': original.etag };
    const added = {
      ...original,
      blocks: [
        ...original.blocks,
        {
          id: 'presence-block',
          kind: 'card',
          name: '',
          cards: [{ id: 'presence-test', kind: 'presence', panel: true, device_id: MOCK.livingRoomLight.id }],
        },
      ],
    };
    try {
      expect((await page.request.put(`${HUB_API}/home/layout`, { headers, data: added })).status()).toBe(200);
      await page.goto(ui.home.path);
      const card = page.locator('.nh-presence-card');
      await expect(card).toBeVisible();
      await expect(card).toContainText('Presence not derived yet');
      await expect(card).not.toContainText('Clear');

      await expect.poll(() => !!sendUpdate).toBe(true);
      sendUpdate!({
        id: derivedId,
        data: { occupied: false, target_count: 0, last_zone: '', empty_seconds: 0 },
      });
      await expect(card).toContainText('Clear');
      await expect(card).not.toContainText('Presence not derived yet');
    } finally {
      const latest = (await (await page.request.get(`${HUB_API}/home/layout`)).json()).data;
      await page.request.put(`${HUB_API}/home/layout`, {
        headers: { ...headers, 'If-Match': latest.etag },
        data: { ...original, revision: latest.revision, etag: latest.etag },
      });
    }
  });
});
