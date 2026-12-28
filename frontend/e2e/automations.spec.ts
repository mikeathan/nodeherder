import { test, expect, signIn, signInAutomationHub, seedMockAutomations, AUTOMATION_HUB_API } from './support/fixtures';
import { ui } from './support/ui';
import { MOCK } from './support/mock';

// Spec 007 US-04 / AC-14: automations list, and saving an unchanged automation must send
// exactly the payload the hub provided (no fields added, removed or reordered in arrays).
// Spec 025 AC-06 is the one exception: a zero trigger-action delay is omitted because the
// hub rejects it; the editor's zero delay means "no wait".
test.describe('automations', () => {
  test('binary conditions exclude commands and switching action properties retains typed inputs', async ({ page, ws, request }) => {
    const unauthorized = await request.post(`${AUTOMATION_HUB_API}/__test/dial`);
    expect(unauthorized.status()).toBe(401);
    await signInAutomationHub(page, ui.editor.path('0x0000000000000002'));
    await ui.editor.when(page).selectOption({ label: 'State' });
    await expect(ui.editor.triggerValue(page).getByRole('option')).toHaveText(['Choose a value', 'On', 'Off']);
    await ui.editor.triggerValue(page).selectOption({ label: 'Off' });
    await expect(ui.editor.summary(page)).toContainText('state is Off');
    await ui.editor.addCondition(page).click();
    await ui.editor.conditionProperty(page).selectOption({ label: 'State' });
    await expect(ui.editor.compareWith(page).getByRole('option')).toHaveText(['Choose a value', 'On', 'Off']);
    await ui.editor.compareWith(page).selectOption({ label: 'Off' });
    await ui.editor.addAction(page).click();
    await ui.editor.actionDevice(page).selectOption({ label: 'Test light' });
    await ui.editor.addValue(page).click();
    await ui.editor.propertyToSet(page).selectOption({ label: 'State' });
    await ui.editor.newValue(page).selectOption({ label: 'Toggle' });
    await ui.editor.propertyToSet(page).selectOption({ label: 'Brightness' });
    await expect(ui.editor.numericValue(page)).toHaveValue('');
    await ui.editor.numericValue(page).fill('0');
    await expect(ui.editor.summary(page)).toContainText('brightness to 0 %');
    await ui.editor.propertyToSet(page).selectOption({ label: 'State' });
    await expect(ui.editor.newValue(page).locator('option:checked')).toHaveText('Choose a value');
    expect(ws.sentOf('saveAutomation')).toHaveLength(0);
    expect(ws.sentOf('deviceSetValue')).toHaveLength(0);
  });

  test('a UI-created dial automation toggles a light on and off through the Go engine', async ({ page, ws }) => {
    const dial = '0x0000000000000001';
    const light = '0x0000000000000002';
    await signInAutomationHub(page, ui.editor.path(dial));
    // An empty saved recipe must reopen as an editable list, not crash on null.
    await ui.editor.removeTrigger(page);
    const beforeEmptySave = ws.received.length;
    await ui.editor.save(page);
    await expect.poll(() => ws.received.slice(beforeEmptySave).some((frame) => frame.type === 'automations')).toBeTruthy();
    await ui.automations.open(page, 'Test dial');
    await page.reload();
    await expect(ui.editor.enabled(page)).toBeVisible();
    await expect(ui.editor.when(page)).toHaveCount(0);
    await ui.editor.addTrigger(page).click();
    await ui.editor.enabled(page).check();
    await ui.editor.when(page).selectOption({ label: 'Action' });
    await ui.editor.triggerValue(page).selectOption({ label: 'Button 1 press release' });
    await ui.editor.addAction(page).click();
    await ui.editor.actionDevice(page).selectOption({ label: 'Test light' });
    await ui.editor.addValue(page).click();
    await ui.editor.propertyToSet(page).selectOption({ label: 'State' });
    const value = ui.editor.newValue(page);
    await expect(value.getByRole('option')).toHaveText(['Choose a value', 'On', 'Off', 'Toggle']);
    // Exercise native keyboard selection as well as its accessible name/focus.
    await value.focus();
    await expect(value).toBeFocused();
    await value.press('t');
    await value.press('Tab');
    await expect(value.locator('option:checked')).toHaveText('Toggle');
    await expect(ui.editor.summary(page)).toContainText('set Test light state to Toggle');
    const beforeSave = ws.received.length;
    await ui.editor.save(page);
    const saved = await ws.waitForSent('saveAutomation', (a) => a.id === dial && a.enabled);
    expect(saved.payload.triggers).toHaveLength(1);
    expect(saved.payload.triggers[0].actions[0].exposes).toEqual([{ name: 'state', data: 'TOGGLE' }]);
    expect(saved.payload.triggers[0].actions[0]).not.toHaveProperty('delay');
    await expect.poll(() => ws.received.slice(beforeSave).filter((f) => f.type === 'automations' || f.type === 'operationFailed')
      .map((f) => f.type === 'operationFailed' ? f.payload : f.type)).toEqual(['automations']);

    // Reopen and reload from the backend, proving persistence through its real serializer.
    await expect(page).toHaveURL(/\/viewer$/);
    await ui.automations.open(page, 'Test dial');
    await page.reload();
    await expect(ui.editor.newValue(page).locator('option:checked')).toHaveText('Toggle');
    await expect(ui.editor.summary(page)).toContainText('set Test light state to Toggle');
    await page.goto(ui.devices.path(light));
    await expect(ui.devices.state(page)).not.toBeChecked();
    for (const state of ['ON', 'OFF']) {
      const response = await page.request.post(`${AUTOMATION_HUB_API}/__test/dial`);
      expect(response.ok(), await response.text()).toBeTruthy();
      expect(await response.json()).toEqual({ command: { state: 'TOGGLE' }, confirmedState: state });
      await expect(ui.devices.state(page)).toBeChecked({ checked: state === 'ON' });
      await ws.waitForReceived('deviceUpdated', (p) => p.id === light && p.data.state === state);
    }
    expect(ws.sentOf('deviceSetValue')).toHaveLength(0);
    // Reset must clear a light left ON, not fail the next case at sign-in.
    const leftover = await page.request.post(`${AUTOMATION_HUB_API}/__test/dial`);
    expect(leftover.ok(), await leftover.text()).toBeTruthy();
    expect((await leftover.json()).confirmedState).toBe('ON');
    expect((await page.request.post(`${AUTOMATION_HUB_API}/__test/reset`)).status()).toBe(204);
    await expect(ui.devices.state(page)).toBeChecked({ checked: false });
  });

  test('list shows hub automations', { tag: '@smoke' }, async ({ page, ws }) => {
    await signIn(page, ui.automations.path);
    await ws.waitForReceived('automations');
    await expect(ui.automations.row(page, MOCK.presenceAutomation.name)).toBeVisible();
  });

  test('automation cards keep compact, separated controls at phone and desktop widths', { tag: '@responsive' }, async ({ page, ws }) => {
    await signIn(page, ui.automations.path);
    await ws.waitForReceived('automations');
    const row = ui.automations.row(page, MOCK.presenceAutomation.name);
    await expect(row).toBeVisible();
    await expect(row.locator('.nh-auto-meta')).toContainText('Scheduled');
    await expect(row.locator('.nh-auto-enable')).toContainText(/On|Off/);
    await expect(row.locator('.nh-auto-flow')).toContainText('WHEN');
    await expect(row.locator('.nh-auto-flow')).toContainText('THEN');
    await expect(row).not.toContainText('Test Light Automation');
    const toggle = row.getByRole('switch');
    for (const width of [320, 390, 768, 1280]) {
      await page.setViewportSize({ width, height: 844 });
      const overflow = await page.evaluate(() => {
        const scrollers = [document.documentElement, ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main, .hp-content'))];
        return scrollers.map((el) => el.scrollWidth - el.clientWidth).filter((d) => d > 1);
      });
      expect(overflow, `horizontal overflow at ${width}px`).toEqual([]);
      const card = (await row.boundingBox())!;
      const body = (await row.locator('.nh-auto-body').boundingBox())!;
      const side = (await row.locator('.nh-auto-side').boundingBox())!;
      const toggleBox = (await toggle.boundingBox())!;
      // The switch stays a compact pill rather than stretching nearly square on touch screens.
      expect(toggleBox.width / toggleBox.height).toBeGreaterThan(1.5);
      expect(toggleBox.height).toBeLessThan(32);
      for (const box of [body, side, toggleBox]) {
        expect(box.x, `content inside card at ${width}px`).toBeGreaterThanOrEqual(card.x - 1);
        expect(box.y, `content inside card at ${width}px`).toBeGreaterThanOrEqual(card.y - 1);
        expect(box.x + box.width, `content inside card at ${width}px`).toBeLessThanOrEqual(card.x + card.width + 1);
        expect(box.y + box.height, `content inside card at ${width}px`).toBeLessThanOrEqual(card.y + card.height + 1);
      }
      const overlaps = body.x < side.x + side.width - 1 && body.x + body.width > side.x + 1
        && body.y < side.y + side.height - 1 && body.y + body.height > side.y + 1;
      expect(overlaps, `body and actions overlap at ${width}px`).toBe(false);
      const coarse = await page.evaluate(() => matchMedia('(pointer: coarse)').matches);
      if (coarse) {
        for (const selector of ['.nh-auto-actions .nh-btn', '.nh-auto-more > summary']) {
          const box = (await row.locator(selector).first().boundingBox())!;
          expect(box.width, `${selector} width at ${width}px`).toBeGreaterThanOrEqual(44);
          expect(box.height, `${selector} height at ${width}px`).toBeGreaterThanOrEqual(44);
        }
      }
    }
  });

  test('automation grid shows search and keeps card width stable with many automations', { tag: '@responsive' }, async ({ page }) => {
    await signIn(page, ui.automations.path);
    await seedMockAutomations(page, 12);
    const list = page.locator('.nh-auto-list');
    const count = page.locator('.nh-auto-count');
    const search = page.getByRole('searchbox', { name: 'Search automations' });
    await expect(page.locator('.nh-auto')).toHaveCount(14);
    await expect(search).toBeVisible();
    await expect(count).toHaveText('14 automations · sorted A–Z');

    // Wide desktop: the grid aligns with the page title, stays in 72rem and uses 3 columns.
    await page.setViewportSize({ width: 1600, height: 1000 });
    const titleBox = (await page.locator('#nh-content h1').boundingBox())!;
    const listBox = (await list.boundingBox())!;
    expect(Math.abs(listBox.x - titleBox.x)).toBeLessThanOrEqual(1);
    expect(listBox.width).toBeLessThanOrEqual(72 * 16 + 1);
    const columns = await list.evaluate((el) => getComputedStyle(el).gridTemplateColumns.split(' ').filter(Boolean).length);
    expect(columns).toBe(3);

    const first = page.locator('.nh-auto').first();
    await expect(first.locator('.nh-auto-flow-row')).toHaveCount(2);
    await expect(first.locator('.nh-auto-flow')).toContainText('WHEN');
    await expect(first.locator('.nh-auto-flow')).toContainText('THEN');
    await expect(first).not.toContainText('Synthetic card fixture');

    // Filtering keeps card width stable, reports the count and preserves the no-match state.
    const before = (await first.boundingBox())!;
    await search.fill('Test automation 12');
    await expect(page.locator('.nh-auto')).toHaveCount(1);
    await expect(count).toHaveText('1 of 14 shown');
    const filtered = (await page.locator('.nh-auto').boundingBox())!;
    expect(Math.abs(filtered.width - before.width)).toBeLessThanOrEqual(1);

    await search.fill('no such automation');
    await expect(page.getByText('No automations match')).toBeVisible();
    await expect(count).toHaveText('0 of 14 shown');
    await expect(search).toBeVisible();
    await search.fill('');
    await expect(page.locator('.nh-auto')).toHaveCount(14);

    // Mobile collapses to one column with inline controls and no horizontal overflow.
    await page.setViewportSize({ width: 390, height: 844 });
    const overflow = await page.evaluate(() => {
      const scrollers = [document.documentElement, ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main, .hp-content'))];
      return scrollers.map((el) => el.scrollWidth - el.clientWidth).filter((d) => d > 1);
    });
    expect(overflow).toEqual([]);
    const mobileColumns = await list.evaluate((el) => getComputedStyle(el).gridTemplateColumns.split(' ').filter(Boolean).length);
    expect(mobileColumns).toBe(1);
    await expect(first.locator('.nh-auto-enable')).toContainText(/On|Off/);
    await expect(first.getByRole('switch')).toBeVisible();
  });

  test('view switcher swaps Cards, List and Compact with URL-backed state', { tag: '@responsive' }, async ({ page, ws }) => {
    await signIn(page, ui.automations.path);
    await ws.waitForReceived('automations');
    const name = MOCK.presenceAutomation.name;
    const viewGroup = page.getByRole('group', { name: 'Automation view' });
    const cardsButton = viewGroup.getByRole('button', { name: 'Cards', exact: true });
    const listButton = viewGroup.getByRole('button', { name: 'List', exact: true });
    const compactButton = viewGroup.getByRole('button', { name: 'Compact', exact: true });
    const row = () => page.locator('.nh-auto', { hasText: name });

    // Fewer than five automations still expose the switcher; Cards stays the default grid.
    await expect(viewGroup).toBeVisible();
    await expect(cardsButton).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('.nh-auto-list.is-cards')).toBeVisible();
    await expect(row().locator('.nh-auto-flow-row')).toHaveCount(2);
    await expect(row()).not.toContainText('Test Light Automation');

    // List is a flow lane with two labelled steps, an arrow, metadata and the same menu names.
    await listButton.click();
    await expect(page).toHaveURL(/[?&]view=list(?:&|$)/);
    await expect(listButton).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('.nh-auto-list.is-list')).toBeVisible();
    await expect(row().locator('.nh-auto-flow-step')).toHaveCount(2);
    await expect(row().locator('.nh-auto-flow-step.is-when')).toContainText('WHEN');
    await expect(row().locator('.nh-auto-flow-step.is-then')).toContainText('THEN');
    await expect(row().locator('.nh-auto-flow-arrow')).toBeVisible();
    await expect(row().locator('.nh-auto-enable')).toContainText(/On|Off/);
    await expect(row().locator('.nh-auto-meta')).toContainText('Scheduled');
    await expect(row()).not.toContainText('Test Light Automation');
    await row().locator('summary').click();
    await expect(row().getByRole('button', { name: `History for ${name}`, exact: true })).toBeVisible();
    await expect(row().getByRole('button', { name: `Export ${name}`, exact: true })).toBeVisible();
    await expect(row().getByRole('button', { name: `Copy ${name} ID`, exact: true })).toBeVisible();
    await expect(row().getByRole('button', { name: `Delete ${name}`, exact: true })).toBeVisible();
    await row().locator('summary').click();

    // Compact switches by keyboard, keeps the flow inline and survives a reload.
    await compactButton.focus();
    await expect(compactButton).toBeFocused();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/[?&]view=compact(?:&|$)/);
    await expect(compactButton).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('.nh-auto-list.is-compact')).toBeVisible();
    await expect(row().locator('.nh-auto-compact-tag.is-when')).toHaveText('WHEN');
    await expect(row().locator('.nh-auto-compact-tag.is-then')).toHaveText('THEN');
    await expect(row().locator('.nh-auto-flow')).toContainText('WHEN');
    await expect(row().locator('.nh-auto-flow')).toContainText('THEN');
    await expect(row().locator('.nh-auto-compact-detail')).toContainText('Scheduled');
    await expect(row().locator('.nh-auto-enable')).toContainText(/On|Off/);
    await expect(row()).not.toContainText('Test Light Automation');
    await row().locator('summary').click();
    await expect(row().getByRole('button', { name: `Delete ${name}`, exact: true })).toBeVisible();
    await row().locator('summary').click();
    await page.reload();
    await expect(compactButton).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('.nh-auto-list.is-compact')).toBeVisible();

    // Unrelated query keys survive view changes; Cards cleans the default key; invalid values fall back.
    await page.goto(`${ui.automations.path}?view=list&lens=keep`);
    await expect(page.locator('.nh-auto-list.is-list')).toBeVisible();
    await compactButton.click();
    await expect(page).toHaveURL(/[?&]view=compact(?:&|$)/);
    await expect(page).toHaveURL(/[?&]lens=keep(?:&|$)/);
    await cardsButton.click();
    await expect(page).not.toHaveURL(/[?&]view=/);
    await expect(page).toHaveURL(/[?&]lens=keep(?:&|$)/);
    await expect(cardsButton).toHaveAttribute('aria-pressed', 'true');
    await page.goto(`${ui.automations.path}?view=board`);
    await expect(cardsButton).toHaveAttribute('aria-pressed', 'true');
    await expect(page.locator('.nh-auto-list.is-cards')).toBeVisible();
  });

  test('automation views keep search, counts and controls readable at every width', { tag: '@responsive' }, async ({ page }) => {
    await signIn(page, ui.automations.path);
    await seedMockAutomations(page, 12);
    const viewGroup = page.getByRole('group', { name: 'Automation view' });
    const search = page.getByRole('searchbox', { name: 'Search automations' });
    const count = page.locator('.nh-auto-count');
    const buttons = {
      cards: viewGroup.getByRole('button', { name: 'Cards', exact: true }),
      list: viewGroup.getByRole('button', { name: 'List', exact: true }),
      compact: viewGroup.getByRole('button', { name: 'Compact', exact: true }),
    };
    await expect(page.locator('.nh-auto')).toHaveCount(14);

    for (const view of ['cards', 'list', 'compact'] as const) {
      await buttons[view].click();
      await expect(page.locator(`.nh-auto-list.is-${view}`)).toBeVisible();
      for (const width of [1280, 768, 390, 320]) {
        await page.setViewportSize({ width, height: 900 });
        await expect(page.locator(`.nh-auto-list.is-${view}`)).toBeVisible();
        const overflow = await page.evaluate(() => {
          const scrollers = [document.documentElement, ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main, .hp-content'))];
          return scrollers.map((el) => el.scrollWidth - el.clientWidth).filter((delta) => delta > 1);
        });
        expect(overflow, `${view} horizontal overflow at ${width}px`).toEqual([]);
        const row = page.locator('.nh-auto').first();
        const rowBox = (await row.boundingBox())!;
        expect(rowBox.x, `${view} row inside viewport at ${width}px`).toBeGreaterThanOrEqual(0);
        expect(rowBox.x + rowBox.width, `${view} row inside viewport at ${width}px`).toBeLessThanOrEqual(width + 1);
        for (const selector of ['.nh-auto-flow', '.nh-auto-actions', '.nh-auto-more > summary']) {
          const box = (await row.locator(selector).first().boundingBox())!;
          expect(box.x, `${view} ${selector} inside row at ${width}px`).toBeGreaterThanOrEqual(rowBox.x - 1);
          expect(box.y, `${view} ${selector} inside row at ${width}px`).toBeGreaterThanOrEqual(rowBox.y - 1);
          expect(box.x + box.width, `${view} ${selector} inside row at ${width}px`).toBeLessThanOrEqual(rowBox.x + rowBox.width + 1);
          expect(box.y + box.height, `${view} ${selector} inside row at ${width}px`).toBeLessThanOrEqual(rowBox.y + rowBox.height + 1);
        }
        const enable = row.locator('.nh-auto-enable');
        if (await enable.count()) {
          const box = (await enable.boundingBox())!;
          expect(box.x, `${view} enable inside row at ${width}px`).toBeGreaterThanOrEqual(rowBox.x - 1);
          expect(box.x + box.width, `${view} enable inside row at ${width}px`).toBeLessThanOrEqual(rowBox.x + rowBox.width + 1);
        }
        const coarse = await page.evaluate(() => matchMedia('(pointer: coarse)').matches);
        if (coarse) {
          for (const control of [
            ...(await viewGroup.locator('.nh-view-switch-btn').all()),
            row.locator('.nh-auto-actions .nh-btn').first(),
            row.locator('.nh-auto-more > summary').first(),
          ]) {
            const box = (await control.boundingBox())!;
            expect(box.width, `${view} coarse target width at ${width}px`).toBeGreaterThanOrEqual(44);
            expect(box.height, `${view} coarse target height at ${width}px`).toBeGreaterThanOrEqual(44);
          }
        }

        // List and Compact align every row's identity, flow, switch, Run slot and menu in columns,
        // even when some rows have Run and others only reserve its slot.
        if (width === 1280 && view !== 'cards') {
          const rows = page.locator('.nh-auto');
          const edges = {
            nameLeft: [] as number[], flowLeft: [] as number[], flowRight: [] as number[],
            enableLeft: [] as number[], enableRight: [] as number[], toggleLeft: [] as number[],
            runLeft: [] as number[], runRight: [] as number[], actionsRight: [] as number[], menuRight: [] as number[],
          };
          const totalRows = await rows.count();
          for (let index = 0; index < totalRows; index += 1) {
            const item = rows.nth(index);
            const name = (await item.locator('.nh-auto-name').boundingBox())!;
            const flow = (await item.locator('.nh-auto-flow').boundingBox())!;
            const enable = (await item.locator('.nh-auto-enable').boundingBox())!;
            const toggle = (await item.getByRole('switch').boundingBox())!;
            const runSlot = (await item.locator('.nh-auto-actions > :first-child').boundingBox())!;
            const actions = (await item.locator('.nh-auto-actions').boundingBox())!;
            const menu = (await item.locator('.nh-auto-more').boundingBox())!;
            edges.nameLeft.push(name.x);
            edges.flowLeft.push(flow.x);
            if (view === 'list') edges.flowRight.push(flow.x + flow.width);
            edges.enableLeft.push(enable.x);
            edges.enableRight.push(enable.x + enable.width);
            edges.toggleLeft.push(toggle.x);
            edges.runLeft.push(runSlot.x);
            edges.runRight.push(runSlot.x + runSlot.width);
            edges.actionsRight.push(actions.x + actions.width);
            edges.menuRight.push(menu.x + menu.width);
          }
          for (const [edge, values] of Object.entries(edges)) {
            if (!values.length) continue;
            expect(Math.max(...values) - Math.min(...values), `${view} ${edge} column spread at ${width}px`).toBeLessThanOrEqual(1);
          }
        }
      }
    }

    // Filtering and its count survive every view switch.
    await page.setViewportSize({ width: 1280, height: 900 });
    await buttons.cards.click();
    await search.fill('Test automation 12');
    await expect(page.locator('.nh-auto')).toHaveCount(1);
    await expect(count).toHaveText('1 of 14 shown');
    for (const view of ['list', 'compact', 'cards'] as const) {
      await buttons[view].click();
      await expect(page.locator(`.nh-auto-list.is-${view}`)).toBeVisible();
      await expect(search).toHaveValue('Test automation 12');
      await expect(page.locator('.nh-auto')).toHaveCount(1);
      await expect(page.locator('.nh-auto')).toContainText('Test automation 12');
      await expect(count).toHaveText('1 of 14 shown');
    }
  });

  // Spec 104 + 105: WHEN gains a sun choice and THEN a notify action; the
  // recipe must round-trip through the real Go engine serializer/publish.
  test('a sun trigger with a notify action saves, summarises and persists', { tag: '@responsive' }, async ({ page, ws }) => {
    const dial = '0x0000000000000001';
    await signInAutomationHub(page, ui.editor.path(dial));
    await ui.editor.removeTrigger(page);
    const beforeEmptySave = ws.received.length;
    await ui.editor.save(page);
    await expect.poll(() => ws.received.slice(beforeEmptySave).some((frame) => frame.type === 'automations')).toBeTruthy();
    await ui.automations.open(page, 'Test dial');
    await page.reload();
    await ui.editor.addTrigger(page).click();
    await ui.editor.enabled(page).check();
    await ui.editor.selectTriggerKind(page, 'Sun or twilight');
    await ui.editor.sunEvent(page).selectOption({ label: 'Sunset' });
    await ui.editor.sunOffset(page).fill('-30');
    await expect(ui.editor.summary(page)).toContainText('When the sun sets, 30 minutes earlier');

    await ui.editor.addAction(page).click();
    await ui.editor.actionType(page).selectOption({ label: 'Send notification' });
    await ui.editor.notifyTitle(page).fill('Lamp on');
    await ui.editor.notifyMessage(page).fill('The sunset lamp turned on');
    await expect(ui.editor.actionDevice(page)).toHaveCount(0);
    await expect(ui.editor.summary(page)).toContainText('send a notification “Lamp on”');

    const beforeSave = ws.received.length;
    await ui.editor.save(page);
    const saved = await ws.waitForSent('saveAutomation', (a) => a.id === dial && a.enabled);
    expect(saved.payload.triggers).toHaveLength(1);
    expect(saved.payload.triggers[0]).toMatchObject({ type: 'sun', name: 'sunset', event: 'sunset', offsetMinutes: -30 });
    expect(saved.payload.triggers[0].actions[0]).toMatchObject({
      type: 'notify',
      title: 'Lamp on',
      message: 'The sunset lamp turned on',
      priority: 3,
    });
    await expect.poll(() => ws.received.slice(beforeSave).filter((f) => f.type === 'automations' || f.type === 'operationFailed')
      .map((f) => f.type === 'operationFailed' ? f.payload : f.type)).toEqual(['automations']);

    // Reopen from the hub: sun WHEN + notify THEN survive the round-trip.
    await expect(page).toHaveURL(/\/viewer$/);
    await ui.automations.open(page, 'Test dial');
    await page.reload();
    await expect(ui.editor.summary(page)).toContainText('When the sun sets, 30 minutes earlier');
    await expect(ui.editor.summary(page)).toContainText('send a notification “Lamp on”');
    await expect(ui.editor.sunOffset(page)).toHaveValue('-30');

    await page.getByRole('link', { name: /Hub & MQTT/ }).click();
    await expect(page).toHaveURL(/\/settings\?section=general$/);
    await expect(page.getByRole('heading', { level: 2, name: 'Hub & MQTT', exact: true })).toBeVisible();
    await expect(
      page.getByRole('navigation', { name: 'Settings categories' }).getByRole('link', { name: 'Hub', exact: true })
    ).toHaveAttribute('aria-current', 'true');
    await expect(
      page.getByRole('navigation', { name: 'Hub settings' }).getByRole('link', { name: 'Hub & MQTT', exact: true })
    ).toHaveAttribute('aria-current', 'page');
  });

  test('editor groups settings, health and readable layout on every width', { tag: '@responsive' }, async ({ page }) => {
    const dial = '0x0000000000000001';
    await signInAutomationHub(page, ui.editor.path(dial));
    expect((await page.request.post(`${AUTOMATION_HUB_API}/__test/seed-dial`)).status()).toBe(204);
    await page.reload();

    await expect(page.locator('.nh-rule-summary')).toContainText('When Test dial action');
    await expect(page.getByRole('heading', { name: 'Rule settings', exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Health', exact: true })).toBeVisible();
    await expect(ui.editor.enabled(page)).toBeChecked();
    await expect(page.locator('.nh-health-run')).toContainText('No runs recorded yet');

    await ui.editor.description(page).fill('Lights the hall for late-night trips.');
    await expect(page.locator('.nh-dirty')).toContainText('Unsaved changes');

    await ui.editor.history(page).click();
    const dialog = page.getByRole('dialog', { name: /Run history/ });
    await expect(dialog).toBeVisible();
    await dialog.getByRole('button', { name: 'Close', exact: true }).last().click();

    await page.locator('.nh-advanced > summary').click();
    await expect(page.locator('.nh-advanced pre')).toContainText('"id": "0x0000000000000001"');
    await expect(page.locator('.nh-advanced').getByRole('button', { name: 'Delete automation', exact: true })).toBeVisible();
    await page.locator('.nh-advanced').getByRole('button', { name: 'Delete automation', exact: true }).click();
    const confirmDelete = page.getByRole('dialog', { name: /^Delete/ });
    await expect(confirmDelete).toContainText('all its triggers are removed');
    await confirmDelete.getByRole('button', { name: 'Cancel', exact: true }).click();
    await page.locator('.nh-action-details > summary').first().click();
    await expect(page.getByLabel('Wait before acting', { exact: true })).toBeVisible();

    for (const width of [320, 390, 768, 1280]) {
      await page.setViewportSize({ width, height: 844 });
      const overflow = await page.evaluate(() => {
        const scrollers = [document.documentElement, ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main, .hp-content'))];
        return scrollers.map((el) => el.scrollWidth - el.clientWidth).filter((d) => d > 1);
      });
      expect(overflow, `horizontal overflow at ${width}px`).toEqual([]);
      await expect(page.locator('.nh-savebar')).toBeVisible();
      await expect(page.locator('.nh-rule-summary')).toBeVisible();
    }
  });

  test('saving an unchanged automation round-trips the hub payload', async ({ page, ws }) => {
    await signIn(page, ui.automations.path);
    const list = await ws.waitForReceived('automations');
    const original = list.payload.find((a: any) => a.id === MOCK.presenceAutomation.id);
    expect(original).toBeTruthy();
    await ui.automations.open(page, MOCK.presenceAutomation.name);
    await expect(page).toHaveURL(new RegExp(ui.editor.path(MOCK.presenceAutomation.id)));
    await ui.editor.save(page);
    const saved = await ws.waitForSent('saveAutomation');
    expect(saved.payload).toEqual(original);
  });

  test('an orphaned recipe is visible and re-targets to a replacement device', { tag: '@responsive' }, async ({ page, ws }) => {
    const orphan = '0x0000000000000004';
    const light = '0x0000000000000002';
    await signInAutomationHub(page, ui.automations.path);
    const seeded = await page.request.post(`${AUTOMATION_HUB_API}/__test/orphan`);
    expect(seeded.status()).toBe(204);
    await page.reload();

    const orphanRow = page.locator(`[data-automation="${orphan}"]`);
    await expect(orphanRow).toBeVisible();
    await expect(orphanRow).toContainText('Device missing');
    await expect(orphanRow.getByRole('button', { name: /^Run/ })).toHaveCount(0);
    await expect(orphanRow.getByRole('switch')).toHaveCount(0);

    // Unready recipes keep their status, issue and editor link in List and Compact too.
    const viewGroup = page.getByRole('group', { name: 'Automation view' });
    for (const view of ['List', 'Compact'] as const) {
      await viewGroup.getByRole('button', { name: view, exact: true }).click();
      await expect(orphanRow).toBeVisible();
      await expect(orphanRow).toContainText('Device missing');
      await expect(orphanRow.locator('[class*="issue"]')).toContainText('not in the bridge inventory');
      await expect(orphanRow.getByRole('button', { name: /^Run/ })).toHaveCount(0);
      await expect(orphanRow.getByRole('switch')).toHaveCount(0);
    }

    await orphanRow.locator('.nh-auto-name').click();
    await expect(page).toHaveURL(new RegExp(`/editor/${orphan}$`));
    await expect(page.getByText('Cannot run yet')).toBeVisible();
    await expect(ui.editor.source(page)).toBeVisible();

    // Saving without a source is blocked and sends nothing.
    await ui.editor.save(page);
    await expect(page.locator('#auto-source-err')).toContainText('Choose a replacement device for this automation.');
    expect(ws.sentOf('retargetAutomation')).toHaveLength(0);

    await ui.editor.source(page).selectOption({ label: 'Test light' });
    await ui.editor.save(page);
    await page.getByRole('dialog', { name: /Move .*Test light/ }).getByRole('button', { name: 'Move automation' }).click();
    await expect(page).toHaveURL(/\/viewer$/);

    const movedRow = page.locator(`[data-automation="${light}"]`);
    await expect(movedRow).toBeVisible();
    await expect(movedRow).toContainText('Test light');
    await expect(page.locator(`[data-automation="${orphan}"]`)).toHaveCount(0);

    // The move is persistent and saves the recipe disabled for review.
    await page.reload();
    await expect(page.locator(`[data-automation="${light}"]`)).toContainText('Test light');
    await page.locator(`[data-automation="${light}"] .nh-auto-name`).click();
    await expect(page.getByRole('switch', { name: 'Automation on' })).not.toBeChecked();
    await expect(page.getByRole('link', { name: 'Test light' })).toBeVisible();
  });

  test('run history shows device runs live and clears', { tag: '@smoke' }, async ({ page }) => {
    const dial = '0x0000000000000001';
    await signInAutomationHub(page, ui.automations.path);
    const seeded = await page.request.post(`${AUTOMATION_HUB_API}/__test/seed-dial`);
    expect(seeded.status()).toBe(204);
    await page.reload();

    const row = page.locator(`[data-automation="${dial}"]`);
    await expect(row).toBeVisible();
    expect((await page.request.post(`${AUTOMATION_HUB_API}/__test/dial`)).ok()).toBeTruthy();
    await row.locator('summary').click();
    await row.getByRole('button', { name: 'History for Test dial', exact: true }).click();

    const dialog = page.getByRole('dialog', { name: 'Run history' });
    await expect(dialog).toBeVisible();
    await expect(dialog.locator('.nh-history-row')).toHaveCount(1);
    await expect(dialog.locator('.nh-history-row')).toContainText('Device');
    await expect(dialog.locator('.nh-history-row')).toContainText('Completed');

    // A run while the dialog is open arrives over the automationRun event.
    expect((await page.request.post(`${AUTOMATION_HUB_API}/__test/dial`)).ok()).toBeTruthy();
    await expect(dialog.locator('.nh-history-row')).toHaveCount(2);

    await dialog.getByRole('button', { name: 'Clear history' }).click();
    await expect(dialog.getByText('Clear all run records? The automation stays enabled.')).toBeVisible();
    await dialog.getByRole('button', { name: 'Clear history' }).click();
    await expect(dialog.getByText('No runs recorded yet. History is saved on the hub and kept across restarts.')).toBeVisible();
  });

  test('failed runs appear on the row and can be cleared from Settings', { tag: '@responsive' }, async ({ page }) => {
    const dial = '0x0000000000000001';
    await signInAutomationHub(page, ui.automations.path);
    expect((await page.request.post(`${AUTOMATION_HUB_API}/__test/seed-dial`)).status()).toBe(204);
    expect((await page.request.post(`${AUTOMATION_HUB_API}/__test/record-failure`)).status()).toBe(204);
    await page.reload();

    const row = page.locator(`[data-automation="${dial}"]`);
    await expect(row).toBeVisible();
    const indicator = row.getByRole('button', { name: /1 failed run of 1/ });
    await expect(indicator).toBeVisible();
    await expect(indicator).toContainText('Failed 1×');
    await indicator.click();
    const history = page.getByRole('dialog', { name: 'Run history' });
    await expect(history).toContainText('publish failed');
    await expect(history).toContainText('Failed');
    await history.getByRole('button', { name: 'Close', exact: true }).last().click();

    // The cleanup count comes from the hub summary endpoint, not only the visible
    // inventory rows, so recipes omitted from the inventory are still counted.
    let historyCleared = false;
    await page.route('**/api/automations/history/summary', (route) =>
      route.fulfill({
        contentType: 'application/json',
        body: JSON.stringify(historyCleared ? { runs: 0, automations: 0 } : { runs: 5, automations: 2 }),
      })
    );
    page.on('request', (request) => {
      if (request.method() === 'POST' && request.url().endsWith('/api/automations/history/clear')) {
        historyCleared = true;
      }
    });
    await page.goto('/settings?section=cleanup');
    await expect(page.getByRole('heading', { level: 2, name: 'Data & cleanup', exact: true })).toBeVisible();
    await expect(page.getByRole('heading', { level: 3, name: 'Hub maintenance', exact: true })).toBeVisible();
    expect(await page.evaluate(() => {
      const scrollers = [document.documentElement, ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main, .hp-content'))];
      return scrollers.every((el) => el.scrollWidth - el.clientWidth <= 1);
    })).toBe(true);
    const maintenance = page.locator('.nh-card').filter({ has: page.getByRole('heading', { name: 'Hub maintenance', exact: true }) });
    await expect(page.getByText(/5 saved runs across 2 automations/)).toBeVisible();
    await expect(maintenance.getByRole('link', { name: 'Storage & retention', exact: true })).toBeVisible();
    await expect(maintenance.getByRole('link', { name: 'Logs & diagnostics', exact: true })).toBeVisible();
    await expect(page.getByText('History and archived log deletion stay on the hub roadmap')).toHaveCount(0);

    await maintenance.getByRole('link', { name: 'Storage & retention', exact: true }).click();
    await expect(page).toHaveURL(/\/settings\?section=storage$/);
    await expect(page.getByRole('heading', { level: 2, name: 'Storage & retention', exact: true })).toBeVisible();
    await expect(
      page.getByRole('navigation', { name: 'Settings categories' }).getByRole('link', { name: 'Hub', exact: true })
    ).toHaveAttribute('aria-current', 'true');
    await expect(
      page.getByRole('navigation', { name: 'Hub settings' }).getByRole('link', { name: 'Storage & retention', exact: true })
    ).toHaveAttribute('aria-current', 'page');

    await page.goto('/settings?section=cleanup');
    await expect(page.getByRole('heading', { level: 2, name: 'Data & cleanup', exact: true })).toBeVisible();
    await maintenance.getByRole('link', { name: 'Logs & diagnostics', exact: true }).click();
    await expect(page).toHaveURL(/\/settings\?section=logger$/);
    await expect(page.getByRole('heading', { level: 2, name: 'Logs & diagnostics', exact: true })).toBeVisible();
    await expect(
      page.getByRole('navigation', { name: 'Settings categories' }).getByRole('link', { name: 'Hub', exact: true })
    ).toHaveAttribute('aria-current', 'true');
    await expect(
      page.getByRole('navigation', { name: 'Hub settings' }).getByRole('link', { name: 'Logs & diagnostics', exact: true })
    ).toHaveAttribute('aria-current', 'page');

    await page.goto('/settings?section=cleanup');
    await expect(page.getByRole('heading', { level: 2, name: 'Data & cleanup', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'Clear history' }).click();
    const confirmDialog = page.getByRole('dialog', { name: 'Clear all automation run history?' });
    await expect(confirmDialog).toContainText('Permanently removes 5 saved run records across 2 automations');
    await confirmDialog.getByRole('button', { name: 'Clear history' }).click();
    await expect(page.getByText('Cleared 1 run record across 1 automation.')).toBeVisible();
    await expect(page.getByText('No saved run history.')).toBeVisible();

    await page.goto(ui.automations.path);
    await expect(page.locator(`[data-automation="${dial}"]`).getByRole('button', { name: /Failed/ })).toHaveCount(0);
  });

  // Spec 131: integration signals are first-class in the same sentence-builder editor and
  // clearly marked as integration values without changing existing device/sun recipes.
  test('an integration trigger, condition and notification placeholder save and reopen', { tag: '@responsive' }, async ({ page, ws }) => {
    const automationId = '0x0000000000000013';
    const catalogLoaded = page.waitForResponse(
      (response) => response.url().endsWith('/api/automations/integration-signals') && response.ok()
    );
    await signIn(page, ui.editor.path(automationId));
    await catalogLoaded;
    const card = page.locator('.nh-trig').last();
    await ui.editor.addTrigger(page).click();
    await card
      .getByRole('group', { name: 'What starts this trigger', exact: true })
      .getByRole('button', { name: 'An integration changes', exact: true })
      .click();
    await expect(card.locator('.nh-src.is-integration')).toContainText('Integration');

    await card.getByRole('combobox', { name: 'Integration', exact: true }).selectOption({ label: 'Home air quality' });
    await card.getByRole('combobox', { name: 'Integration signal', exact: true }).selectOption({ label: 'Air quality category' });
    const triggerOperator = card.getByRole('combobox', { name: 'How the integration value is checked', exact: true });
    await expect(triggerOperator.getByRole('option')).toHaveText(['is']);
    await card.getByRole('combobox', { name: 'Trigger value', exact: true }).selectOption({ label: 'Poor' });
    await expect(page.locator('.nh-sentence').last()).toContainText('When integration “Home air quality” air quality category is Poor');

    await card.getByRole('button', { name: 'Add integration condition', exact: true }).click();
    const condition = card.locator('.nh-cond').last();
    await expect(condition).toContainText('Integration value');
    await condition.getByRole('combobox', { name: 'Integration', exact: true }).selectOption({ label: 'Home air quality' });
    await condition.getByRole('combobox', { name: 'Integration signal', exact: true }).selectOption({ label: 'Air quality index' });
    await condition.getByRole('combobox', { name: 'Comparison', exact: true }).selectOption({ label: 'is at least' });
    await condition.getByRole('spinbutton', { name: 'Compare with', exact: true }).fill('80');
    await expect(page.locator('.nh-sentence').last()).toContainText(
      'if integration “Home air quality” air quality index is at least 80 AQI'
    );

    await card.getByRole('button', { name: 'Add action', exact: true }).click();
    await card.getByRole('combobox', { name: 'Action 1 type', exact: true }).selectOption({ label: 'Send notification' });
    await card.getByLabel(/Notification title/).fill('Air alert');
    await card.getByLabel('Message', { exact: true }).fill('Air is ');
    await card.getByRole('combobox', { name: 'Notification integration', exact: true }).selectOption({ label: 'Home air quality' });
    await card.getByRole('combobox', { name: 'Notification signal', exact: true }).selectOption({ label: 'Air quality category' });
    await card.getByRole('button', { name: 'Insert in message', exact: true }).click();
    await expect(card.getByLabel('Message', { exact: true })).toHaveValue('Air is {{integration:mock-air-quality:category}}');
    await expect(page.locator('.nh-sentence').last()).toContainText('send a notification “Air alert”');

    await ui.editor.save(page);
    const saved = await ws.waitForSent(
      'saveAutomation',
      (payload) => payload.id === automationId && payload.triggers?.some((trigger: { instanceId?: string }) => trigger.instanceId === 'mock-air-quality')
    );
    const trigger = saved.payload.triggers.find((entry: { instanceId?: string }) => entry.instanceId === 'mock-air-quality');
    expect(trigger).toMatchObject({
      type: 'integration',
      name: 'mock-air-quality/category',
      instanceId: 'mock-air-quality',
      signal: 'category',
    });
    expect(trigger.conditions).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ type: 'integration', instanceId: 'mock-air-quality', signal: 'category', equality: '=', value: 'poor' }),
        expect.objectContaining({ type: 'integration', instanceId: 'mock-air-quality', signal: 'index', equality: '>=', value: 80 }),
      ])
    );
    expect(trigger.actions[0]).toMatchObject({
      type: 'notify',
      title: 'Air alert',
      message: 'Air is {{integration:mock-air-quality:category}}',
    });

    ws.received.length = 0;
    await page.goto(ui.editor.path(automationId));
    await ws.waitForReceived(
      'automations',
      (list) => Array.isArray(list) && list.some((entry) => entry.id === automationId && entry.triggers?.some((item: { instanceId?: string }) => item.instanceId === 'mock-air-quality'))
    );
    const reopened = page.locator('.nh-trig').last();
    await expect(reopened.locator('.nh-src.is-integration')).toBeVisible();
    await expect(reopened.getByRole('combobox', { name: 'Integration', exact: true }).first().locator('option:checked')).toHaveText('Home air quality');
    await expect(page.locator('.nh-sentence').last()).toContainText('When integration “Home air quality” air quality category is Poor');
    await expect(reopened.getByLabel('Message', { exact: true })).toHaveValue('Air is {{integration:mock-air-quality:category}}');

    // Disabled/stale instances stay visible and explain that fresh data is required.
    await reopened
      .getByRole('combobox', { name: 'Integration', exact: true })
      .first()
      .selectOption({ label: 'Stale fuel prices · Disabled in Integrations' });
    await expect(reopened).toContainText('Disabled in Integrations');
    await expect(reopened.getByRole('combobox', { name: 'Integration signal', exact: true }).first()).toBeEnabled();

    for (const width of [390, 1280]) {
      await page.setViewportSize({ width, height: 844 });
      const overflow = await page.evaluate(() => {
        const scrollers = [document.documentElement, ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main, .hp-content'))];
        return scrollers.map((el) => el.scrollWidth - el.clientWidth).filter((delta) => delta > 1);
      });
      expect(overflow, `horizontal overflow at ${width}px`).toEqual([]);
      await expect(reopened.getByRole('combobox', { name: 'Integration', exact: true }).first()).toBeVisible();
      await expect(reopened.getByRole('button', { name: 'Insert in message', exact: true })).toBeVisible();
    }

    // A saved recipe whose signal then integration disappear stays truthful and editable:
    // the stored signal/enum value stays visible, saving is rejected locally with bounded
    // issues, and no save frame reaches the hub.
    let dropCatalog: 'signals' | 'instance' = 'signals';
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.route('**/api/automations/integration-signals', async (route) => {
      const response = await route.fetch();
      const body = await response.json();
      if (dropCatalog === 'instance') {
        body.instances = body.instances.filter((entry: { id: string }) => entry.id !== 'mock-air-quality');
      } else {
        body.instances = body.instances.map((entry: { id: string; signals?: unknown[] }) =>
          entry.id === 'mock-air-quality' ? { ...entry, signals: [] } : entry
        );
      }
      await route.fulfill({ response, json: body });
    });
    await page.goto(ui.editor.path(automationId));
    const missingSignalRecipe = page.locator('.nh-trig').last();
    await expect(
      missingSignalRecipe.getByRole('combobox', { name: 'Integration signal', exact: true }).first().locator('option:checked')
    ).toHaveText('category (unavailable)');
    await expect(
      missingSignalRecipe.getByRole('combobox', { name: 'Trigger value', exact: true }).locator('option:checked')
    ).toHaveText('poor (unavailable)');
    await expect(
      missingSignalRecipe.locator('.nh-cond').last().getByRole('spinbutton', { name: 'Compare with', exact: true })
    ).toHaveValue('80');
    const sentBefore = ws.sentOf('saveAutomation').length;
    await ui.editor.save(page);
    await expect(page.locator('.nh-sum-list')).toContainText('This integration signal is no longer available.');
    expect(ws.sentOf('saveAutomation')).toHaveLength(sentBefore);

    dropCatalog = 'instance';
    await page.goto(ui.editor.path(automationId));
    const missingInstanceRecipe = page.locator('.nh-trig').last();
    await expect(
      missingInstanceRecipe.getByRole('combobox', { name: 'Integration', exact: true }).first().locator('option:checked')
    ).toHaveText('mock-air-quality (unavailable)');
    await expect(
      missingInstanceRecipe.getByRole('combobox', { name: 'Integration signal', exact: true }).first().locator('option:checked')
    ).toHaveText('category (unavailable)');
    await expect(
      missingInstanceRecipe.getByRole('combobox', { name: 'Trigger value', exact: true }).locator('option:checked')
    ).toHaveText('poor (unavailable)');
    await ui.editor.save(page);
    await expect(page.locator('.nh-sum-list')).toContainText('This integration is no longer available.');
    expect(ws.sentOf('saveAutomation')).toHaveLength(sentBefore);
  });
});

test('template gallery creates a disabled sunset automation from compatible devices', async ({ page, ws }) => {
  await signInAutomationHub(page, '/creator');
  await expect(page.getByRole('heading', { name: 'Start from a template' })).toBeVisible();
  const gallery = page.locator('.nh-tpl-section');
  await expect(gallery.locator('.nh-tpl-card')).toHaveCount(5);
  await gallery.getByRole('button', { name: 'Use template Light on at sunset' }).click();
  const dialog = page.getByRole('dialog', { name: 'Light on at sunset' });
  await expect(dialog).toBeVisible();
  const light = dialog.getByRole('combobox', { name: 'Light or smart plug', exact: true });
  await expect(light.getByRole('option')).toHaveText(['Choose a compatible device', 'Test light']);
  await light.selectOption({ label: 'Test light' });
  await expect(light.locator('option:checked')).toHaveText('Test light');
  await expect(dialog.locator('.nh-tpl-preview')).toContainText('When the sun sets, then set Test light state to On.');
  await expect(dialog.getByRole('button', { name: 'Create automation' })).toBeEnabled();

  await page.setViewportSize({ width: 390, height: 844 });
  const overflow = await page.evaluate(() => {
    const scrollers = [
      document.documentElement,
      ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main, .hp-content, .nh-dialog-body')),
    ];
    return scrollers.map((el) => el.scrollWidth - el.clientWidth).filter((delta) => delta > 1);
  });
  expect(overflow).toEqual([]);
  await expect(dialog.getByRole('button', { name: 'Create automation' })).toBeVisible();
  await page.setViewportSize({ width: 1280, height: 800 });

  await dialog.getByRole('button', { name: 'Create automation' }).click();
  const saved = await ws.waitForSent('saveAutomation', (payload) => payload.id === '0x0000000000000002');
  expect(saved.payload).toMatchObject({
    id: '0x0000000000000002',
    friendlyname: 'Test light',
    enabled: false,
    triggers: [
      {
        type: 'sun',
        event: 'sunset',
        offsetMinutes: 0,
        conditions: [],
        actions: [{ id: '0x0000000000000002', type: 'trigger', exposes: [{ name: 'state', data: 'ON' }] }],
      },
    ],
  });
  await expect(page).toHaveURL(/\/editor\/0x0000000000000002$/);
  await expect(page.locator('.nh-sentence')).toContainText('When the sun sets, then set Test light state to On.');
  await expect(ui.editor.enabled(page)).not.toBeChecked();
});

test('import maps referenced devices, rejects malformed files and supports explicit replacement', async ({ page, ws }) => {
  const bundle = {
    version: 2,
    exportedAt: '2026-12-28T10:00:00.000Z',
    devices: [
      { id: 'old-dial', friendly_name: 'Test dial' },
      { id: 'old-light', friendly_name: 'Test light' },
    ],
    automations: [
      {
        id: 'old-dial',
        type: 'device',
        friendlyname: 'Old dial rule',
        description: 'Imported test',
        enabled: true,
        schedules: [],
        triggers: [
          {
            name: 'action',
            type: 'deviceTrigger',
            conditions: [{ type: 'expose', name: 'action', value: 'button_1_press_release', equality: '=' }],
            actions: [{ id: 'old-light', type: 'trigger', exposes: [{ name: 'state', data: 'ON' }], publishMode: 'batch' }],
          },
        ],
      },
    ],
  };
  const importDialog = () => page.getByRole('dialog', { name: 'Import automations' });
  await signInAutomationHub(page, ui.automations.path);
  await page.getByRole('button', { name: 'Import', exact: true }).click();
  let dialog = importDialog();
  await expect(dialog).toBeVisible();
  const input = dialog.getByLabel('Automation export file');
  await input.setInputFiles({ name: 'broken.json', mimeType: 'application/json', buffer: Buffer.from('{') });
  await expect(dialog.getByRole('alert')).toHaveText('That file is not valid JSON.');
  expect(ws.sentOf('saveAutomation')).toHaveLength(0);

  await input.setInputFiles({
    name: 'household.json',
    mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify(bundle)),
  });
  await expect(dialog.getByRole('combobox', { name: 'Local device for Test dial', exact: true }).locator('option:checked')).toHaveText('Test dial');
  await expect(dialog.getByRole('combobox', { name: 'Local device for Test light', exact: true }).locator('option:checked')).toHaveText('Test light');
  await expect(dialog.locator('.nh-import-item')).toContainText('Ready');
  await expect(dialog.locator('.nh-import-preview')).toContainText(
    'When Test dial action is Button 1 press release, then set Test light state to On.'
  );
  const importButton = dialog.getByRole('button', { name: 'Import 1 automation', exact: true });
  await expect(importButton).toBeEnabled();

  await page.setViewportSize({ width: 390, height: 844 });
  const overflow = await page.evaluate(() => {
    const scrollers = [
      document.documentElement,
      ...Array.from(document.querySelectorAll<HTMLElement>('.nh-app-main, .hp-content, .nh-dialog-body')),
    ];
    return scrollers.map((el) => el.scrollWidth - el.clientWidth).filter((delta) => delta > 1);
  });
  expect(overflow).toEqual([]);
  await expect(importButton).toBeVisible();
  await page.setViewportSize({ width: 1280, height: 800 });

  await importButton.click();
  const saved = await ws.waitForSent('saveAutomation', (payload) => payload.id === '0x0000000000000001');
  expect(saved.payload).toMatchObject({
    id: '0x0000000000000001',
    friendlyname: 'Test dial',
    enabled: false,
    triggers: [
      {
        name: 'action',
        type: 'deviceTrigger',
        conditions: [{ type: 'expose', name: 'action', value: 'button_1_press_release', equality: '=' }],
        actions: [{ id: '0x0000000000000002', type: 'trigger', exposes: [{ name: 'state', data: 'ON' }] }],
      },
    ],
  });
  await ws.waitForReceived('automations', (list) => Array.isArray(list) && list.some((item) => item.id === '0x0000000000000001'));
  await expect(dialog).toHaveCount(0);

  // Re-importing onto an occupied host is blocked until the user explicitly allows replacement.
  const secondBundle = {
    ...bundle,
    automations: [{ ...bundle.automations[0], description: 'Imported again', friendlyname: 'Old dial rule 2' }],
  };
  await page.getByRole('button', { name: 'Import', exact: true }).click();
  dialog = importDialog();
  await dialog.getByLabel('Automation export file').setInputFiles({
    name: 'household.json',
    mimeType: 'application/json',
    buffer: Buffer.from(JSON.stringify(secondBundle)),
  });
  await expect(dialog).toContainText('This device already has an automation.');
  const replaceButton = dialog.getByRole('button', { name: 'Import 1 automation', exact: true });
  await expect(replaceButton).toBeDisabled();
  await dialog.getByRole('checkbox', { name: 'Replace the existing automation on Test dial' }).check();
  await expect(replaceButton).toBeEnabled();
  await replaceButton.click();
  const replaced = await ws.waitForSent('saveAutomation', (payload) => payload.description === 'Imported again');
  expect(replaced.payload).toMatchObject({ id: '0x0000000000000001', friendlyname: 'Test dial', enabled: false });
  await expect(dialog).toHaveCount(0);
});

test('cleanup maps malformed history summary responses to a bounded error', async ({ page }) => {
  let body = 'null';
  await page.route('**/api/automations/history/summary', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body })
  );
  await signIn(page, '/settings?section=cleanup');
  const message = 'The hub returned an invalid run history summary. You can still clear all saved run history.';
  await expect(page.getByText(message)).toBeVisible();
  for (const nextBody of ['not-json', JSON.stringify({ runs: 1.5, automations: 0 })]) {
    body = nextBody;
    await page.reload();
    await expect(page.getByText(message)).toBeVisible();
  }
});
