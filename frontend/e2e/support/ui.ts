import { Locator, Page } from '@playwright/test';

/*
 * Page objects: the only file that knows how screens are built. Specs describe user flows
 * and wire contracts; when the UI is redesigned only this file changes (ADR-002).
 * Current implementation: spec 007 Hearth + Panel UI.
 */

/** Match the exact integration type heading, avoiding e.g. Weather inside "Severe weather alerts". */
function catalogType(page: Page, type: string): Locator {
  return page.locator('.catalog-type').filter({ has: page.getByText(type, { exact: true }) }).first();
}

/** Opens the navigation drawer on narrow screens; no-op when the sidebar is visible. */
async function openNav(page: Page) {
  // AppShell is deferred: absence of its menu is not evidence of a desktop sidebar.
  const nav = page.getByRole('navigation', { name: 'Main', includeHidden: true });
  await nav.waitFor({ state: 'attached' });
  const menu = page.getByRole('button', { name: 'Open navigation' });
  if (await menu.isVisible() && await menu.getAttribute('aria-expanded') !== 'true') await menu.click();
  await nav.waitFor({ state: 'visible' });
}

async function historyOptions(page: Page): Promise<Locator> {
  const history = page.getByRole('region', { name: 'Device history' });
  await history.waitFor({ state: 'visible' });
  const trigger = history.getByRole('button', { name: 'History options', exact: true });
  if (!await trigger.isVisible()) return history;
  const sheet = page.getByRole('dialog', { name: 'History options', exact: true });
  if (!await sheet.isVisible()) await trigger.click();
  await sheet.waitFor({ state: 'visible' });
  return sheet;
}

export const ui = {
  history: {
    openOptions: historyOptions,
    closeOptions: async (page: Page) => {
      const sheet = page.getByRole('dialog', { name: 'History options', exact: true });
      if (await sheet.isVisible()) await sheet.getByRole('button', { name: 'Close', exact: true }).click();
    },
    setMode: async (page: Page, label: 'History' | 'Statistics') => {
      const options = await historyOptions(page);
      if (await options.getAttribute('role') === 'dialog') await options.getByRole('combobox', { name: 'View', exact: true }).selectOption({ label });
      else await options.getByRole('button', { name: label, exact: true }).click();
    },
    currentMode: async (page: Page) => {
      const history = page.getByRole('region', { name: 'Device history' });
      const trigger = history.getByRole('button', { name: 'History options', exact: true });
      if (await trigger.isVisible()) return (await trigger.getAttribute('aria-description'))?.replace('Current view: ', '');
      return history.getByRole('group', { name: 'History mode' }).getByRole('button', { pressed: true }).textContent();
    },
    action: async (page: Page, name: 'Refresh history' | 'Export CSV') => {
      await (await historyOptions(page)).getByRole('button', { name, exact: true }).click();
    },
    chartAction: async (page: Page, name: string) => {
      const chart = page.locator('[data-history-chart]');
      const tools = chart.locator('.mobile-chart-tools');
      const summary = tools.locator('summary');
      const mobile = await summary.isVisible();
      if (mobile && await tools.getAttribute('open') === null) await summary.click();
      await chart.getByRole('button', { name, exact: true }).click();
      if (mobile) await summary.click();
    },
    choose: async (page: Page, name: 'Entity' | 'Period', label: string) => {
      const group = page.getByRole('region', { name: 'Device history' }).getByRole('group', { name, exact: true });
      await group.waitFor({ state: 'visible' });
      await group.getByRole('combobox').selectOption({ label });
    },
    selected: async (page: Page, name: 'Entity' | 'Period') => {
      const group = page.getByRole('region', { name: 'Device history' }).getByRole('group', { name, exact: true });
      await group.waitFor({ state: 'visible' });
      return group.getByRole('combobox').locator('option:checked').textContent();
    },
  },
  login: {
    signInButton: (page: Page): Locator => page.getByRole('button', { name: /sign in with google/i }),
  },
  integrations: {
    open: async (page: Page) => page.getByRole('button', { name: 'Add integration', exact: true }).click(),
    selectType: async (page: Page, type: string) => catalogType(page, type).click(),
    providerRow: (page: Page, provider?: string): Locator => {
      const rows = page.locator('.catalog-provider-row');
      return provider ? rows.filter({ hasText: provider }).first() : rows.first();
    },
    setup: async (page: Page, type: string, provider?: string) => {
      await page.getByRole('button', { name: 'Add integration', exact: true }).click();
      await catalogType(page, type).click();
      const row = provider
        ? page.locator('.catalog-provider-row').filter({ hasText: provider }).first()
        : page.locator('.catalog-provider-row').first();
      // A local provider has no wizard, so its primary action reads "Add" rather than "Set up".
      await row.getByRole('button', { name: /^(Set up|Add)$/ }).click();
    },
    configure: async (page: Page, type: string, provider?: string) => {
      await page.getByRole('button', { name: 'Add integration', exact: true }).click();
      await catalogType(page, type).click();
      await (provider ? page.locator('.catalog-provider-row').filter({ hasText: provider }).first() : page.locator('.catalog-provider-row').first())
        .getByRole('link', { name: 'Configure operations', exact: true })
        .click();
    },
  },
  shell: {
    openNav,
    nav: (page: Page): Locator => page.getByRole('navigation', { name: 'Main' }),
    signOut: async (page: Page) => {
      await openNav(page);
      await page.getByRole('navigation', { name: 'Main' }).getByRole('button', { name: 'Sign out' }).click();
    },
  },
  home: {
    path: '/groupdashboard',
    groupTitles: (page: Page): Locator => page.locator('.nh-area-head h2'),
    area: (page: Page, group: string): Locator => page.locator(`section[data-area="${group}"]`),
    tile: (page: Page, group: string, label: string): Locator =>
      page.locator(`section[data-area="${group}"] .nh-tile`, { has: page.locator('.nh-tile-label', { hasText: new RegExp(label, 'i') }) }).first(),
    toggleControl: (tile: Locator): Locator => tile.locator('button.nh-tile-ic'),
    editLayout: async (page: Page) => page.getByRole('button', { name: 'Edit layout' }).click(),
    done: async (page: Page) => page.getByRole('button', { name: 'Done' }).click(),
    moveLater: (page: Page, group: string): Locator => page.getByRole('button', { name: `Move ${group} later` }),
    dragHandle: (page: Page, group: string): Locator => page.locator(`section[data-area="${group}"] .nh-area-handle`),
  },
  overview: {
    path: '/overview',
    activitySwitch: (page: Page): Locator => page.getByRole('switch', { name: 'Record recent activity' }),
    activityRows: (page: Page): Locator => page.locator('.nh-feed-row'),
  },
  panel: {
    path: '/panel',
    roomTabs: (page: Page): Locator => page.getByRole('tablist', { name: 'Rooms' }).getByRole('tab'),
    exit: (page: Page): Locator => page
      .getByRole('navigation', { name: 'Panel', exact: true })
      .getByRole('button', { name: 'Exit panel', exact: true }),
  },
  automations: {
    path: '/viewer',
    row: (page: Page, name: string): Locator => page.locator('.nh-auto', { hasText: name }),
    open: async (page: Page, name: string) => page.locator('.nh-auto-name', { hasText: name }).click(),
  },
  editor: {
    path: (id: string) => `/editor/${id}`,
    save: async (page: Page) => page.getByRole('button', { name: 'Save', exact: true }).click(),
    enabled: (page: Page) => page.getByRole('switch', { name: 'Automation on' }),
    description: (page: Page) => page.getByRole('textbox', { name: 'Description', exact: true }),
    history: (page: Page) => page.getByRole('button', { name: 'History', exact: true }),
    addTrigger: (page: Page) => page.getByRole('button', { name: 'Add trigger', exact: true }),
    removeTrigger: async (page: Page) => {
      await page.getByRole('button', { name: 'Delete trigger', exact: true }).click();
      await page.getByRole('dialog', { name: 'Delete trigger 1?' }).getByRole('button', { name: 'Delete trigger', exact: true }).click();
    },
    when: (page: Page) => page.getByRole('combobox', { name: 'Property that starts this trigger', exact: true }),
    source: (page: Page) => page.getByRole('combobox', { name: 'Replacement device', exact: true }),
    triggerKind: (page: Page) => page.getByRole('group', { name: 'What starts this trigger', exact: true }),
    selectTriggerKind: async (page: Page, label: 'This device changes' | 'Sun or twilight' | 'An integration changes') => {
      await page.getByRole('group', { name: 'What starts this trigger', exact: true }).getByRole('button', { name: label, exact: true }).click();
    },
    triggerOperator: (page: Page) => page.getByRole('combobox', { name: 'How the trigger value is checked', exact: true }),
    triggerValue: (page: Page) => page.getByRole('combobox', { name: 'Trigger value', exact: true }),
    sunEvent: (page: Page) => page.getByRole('combobox', { name: 'Sun event', exact: true }),
    sunOffset: (page: Page) => page.getByLabel(/Offset in minutes/),
    actionType: (page: Page, index = 1) => page.getByRole('combobox', { name: `Action ${index} type`, exact: true }),
    notifyTitle: (page: Page) => page.getByLabel(/Notification title/),
    notifyMessage: (page: Page) => page.getByLabel('Message', { exact: true }),
    addCondition: (page: Page) => page.getByRole('button', { name: 'Add value condition', exact: true }),
    conditionProperty: (page: Page) => page.getByRole('combobox', { name: 'Property', exact: true }),
    compareWith: (page: Page) => page.getByRole('combobox', { name: 'Compare with', exact: true }),
    addAction: (page: Page) => page.getByRole('button', { name: 'Add action', exact: true }),
    actionDevice: (page: Page) => page.getByRole('combobox', { name: 'Action 1 device', exact: true }),
    addValue: (page: Page) => page.getByRole('button', { name: 'Add value', exact: true }),
    propertyToSet: (page: Page) => page.getByRole('combobox', { name: 'Property to set', exact: true }),
    newValue: (page: Page) => page.getByRole('combobox', { name: 'New value', exact: true }),
    numericValue: (page: Page) => page.getByRole('spinbutton', { name: 'New value', exact: true }),
    summary: (page: Page) => page.locator('.nh-sentence'),
  },
  devices: {
    path: (id: string) => `/devicepage/${id}`,
    state: (page: Page) => page.getByRole('switch', { name: 'State', exact: true }),
    listPath: '/devicelist',
    listRows: (page: Page): Locator => page.locator('tbody tr'),
    openFromList: async (page: Page, name: string) => page.getByRole('link', { name: new RegExp(`^${name}`) }).first().click(),
    pageTitle: (page: Page): Locator => page.locator('h1'),
  },
};
