import { test, expect, signIn } from './support/fixtures';
import { colorChannels, resolvedColor } from './support/contrast';

/** Asserts the strong status tokens keep their intended amber/blue/red hues. */
async function expectStatusHues(page: import('@playwright/test').Page): Promise<void> {
  const scope = page.locator('body');
  const [warn, info, danger, muted] = await Promise.all([
    resolvedColor(scope, '--nh-warn-strong'),
    resolvedColor(scope, '--nh-info-strong'),
    resolvedColor(scope, '--nh-danger-strong'),
    resolvedColor(scope, '--nh-text-muted'),
  ]);
  const [wr, wg, wb] = colorChannels(warn);
  const [ir, ig, ib] = colorChannels(info);
  const [dr, dg, db] = colorChannels(danger);
  const [mr, mg, mb] = colorChannels(muted);
  expect(wr).toBeGreaterThan(wg);
  expect(wg).toBeGreaterThan(wb);
  expect(wr - wb).toBeGreaterThan(40);
  expect(ib).toBeGreaterThan(ig);
  expect(ig).toBeGreaterThan(ir);
  expect(ib - ir).toBeGreaterThan(40);
  expect(dr).toBeGreaterThan(dg);
  expect(dr).toBeGreaterThan(db);
  expect(dr - dg).toBeGreaterThan(40);
  // Red danger must stay distinct from amber warn: lower green, higher blue.
  expect(dg).toBeLessThan(wg);
  expect(db).toBeGreaterThan(wb);
  expect(Math.abs(dg - db)).toBeLessThan(20);
  // Muted text is a neutral blue-grey, not a strong state hue.
  expect(Math.max(mr, mg, mb) - Math.min(mr, mg, mb)).toBeLessThan(60);
}

test('strong status tokens keep their amber, blue and red hues in both themes', async ({ page }) => {
  await signIn(page, '/groupdashboard');
  await expect(page.locator('html')).toHaveAttribute('data-mode', 'light');
  await expectStatusHues(page);

  await page.evaluate(() => {
    localStorage.setItem('nodeherder_theme', JSON.stringify({
      v: 1,
      mode: 'dark',
      theme: 'fleece',
      accent: 'theme',
      density: 'comfortable',
      radius: 14,
      fontScale: 100,
      effects: true,
    }));
  });
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-mode', 'dark');
  await expectStatusHues(page);
});
