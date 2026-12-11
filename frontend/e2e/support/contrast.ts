import { expect, type Locator } from '@playwright/test';

type Rgba = [number, number, number, number];

/** Parses computed CSS rgb(), rgba() and color(srgb …) values into 0–255 channels plus alpha. */
function parseColor(value: string): Rgba {
  const rgb = value.match(/^rgba?\(([^)]+)\)$/i);
  if (rgb) {
    const parts = rgb[1].split(/[,/ ]+/).map(Number);
    return [parts[0] ?? 0, parts[1] ?? 0, parts[2] ?? 0, parts[3] ?? 1];
  }
  const srgb = value.match(/^color\(srgb\s+([^)]+)\)$/i);
  if (srgb) {
    const parts = srgb[1].split(/[\s/]+/).map(Number);
    return [(parts[0] ?? 0) * 255, (parts[1] ?? 0) * 255, (parts[2] ?? 0) * 255, parts[3] ?? 1];
  }
  if (value === 'transparent') return [0, 0, 0, 0];
  throw new Error(`Unsupported CSS colour: ${value}`);
}

/** Composites a possibly translucent colour over an opaque background. */
function composite([r, g, b, a]: Rgba, [br, bg, bb]: [number, number, number]): [number, number, number] {
  return [r * a + br * (1 - a), g * a + bg * (1 - a), b * a + bb * (1 - a)];
}

/** WCAG relative luminance for an opaque 0–255 RGB colour. */
function luminance([r, g, b]: [number, number, number]): number {
  const channel = (value: number) => {
    const s = value / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * channel(r) + 0.7152 * channel(g) + 0.0722 * channel(b);
}

/**
 * WCAG contrast ratio for foreground/background colours, with optional compositing.
 * `foregroundOpacity` carries the element's rendered opacity so decorative fades do not
 * overstate the contrast of meaningful text or glyphs.
 */
export function contrastRatio(
  foreground: string,
  background: string,
  base = 'rgb(255, 255, 255)',
  foregroundOpacity = 1
): number {
  const baseRgb = parseColor(base);
  const backgroundRgb = composite(parseColor(background), baseRgb.slice(0, 3) as [number, number, number]);
  const foregroundColor = parseColor(foreground);
  foregroundColor[3] *= foregroundOpacity;
  const foregroundRgb = composite(foregroundColor, backgroundRgb);
  const [lighter, darker] = [luminance(foregroundRgb), luminance(backgroundRgb)].sort((a, b) => b - a);
  return (lighter + 0.05) / (darker + 0.05);
}

/** Resolves a CSS custom property to the colour an element would render. */
export async function resolvedColor(scope: Locator, token: string): Promise<string> {
  return scope.evaluate((element, name) => {
    const raw = getComputedStyle(element).getPropertyValue(name).trim();
    if (!raw || !CSS.supports('color', raw)) throw new Error(`Invalid CSS colour token: ${name}`);
    const probe = document.createElement('span');
    probe.style.color = raw;
    element.appendChild(probe);
    const color = getComputedStyle(probe).color;
    probe.remove();
    return color;
  }, token);
}

/** RGB channels (0–255) for a computed CSS colour. */
export function colorChannels(value: string): [number, number, number] {
  const [r, g, b] = parseColor(value);
  return [r, g, b];
}

/** Alpha channel (0–1) for a computed CSS colour. */
export function colorAlpha(value: string): number {
  return parseColor(value)[3];
}

/** Asserts an element's computed colour matches a design token. */
export async function expectColorToken(locator: Locator, token: string): Promise<void> {
  await expect(locator).toHaveCSS('color', await resolvedColor(locator, token));
}

/** Asserts the light-theme surface has no gradient, inset rail, status wash or border. */
export async function expectFlatSurface(locator: Locator): Promise<void> {
  await expect(locator).toHaveCSS('background-image', 'none');
  await expect(locator).not.toHaveCSS('box-shadow', /inset/);
  const state = await locator.evaluate((element) => ({
    isOn: element.classList.contains('is-on'),
    borders: [getComputedStyle(element).borderTopColor, getComputedStyle(element).borderRightColor, getComputedStyle(element).borderBottomColor, getComputedStyle(element).borderLeftColor],
  }));
  if (!state.isOn) {
    await expect(locator).toHaveCSS('background-color', await resolvedColor(locator, '--nh-surface'));
  }
  expect(state.borders.map(colorAlpha)).toEqual([0, 0, 0, 0]);
}

/** Asserts all four borders use the normal theme border. */
export async function expectThemeBorder(locator: Locator): Promise<void> {
  const border = await resolvedColor(locator, '--nh-border');
  const borders = await locator.evaluate((element) => {
    const style = getComputedStyle(element);
    return [style.borderTopColor, style.borderRightColor, style.borderBottomColor, style.borderLeftColor];
  });
  expect(borders).toEqual([border, border, border, border]);
}

/** Asserts the dark-theme surface has no gradient, inset rail, status wash or border. */
export async function expectDarkSurface(locator: Locator): Promise<void> {
  await expect(locator).toHaveCSS('background-image', 'none');
  await expect(locator).not.toHaveCSS('box-shadow', /inset/);
  await expect(locator).toHaveCSS('background-color', await resolvedColor(locator, '--nh-surface'));
  await expectThemeBorder(locator);
}

/** Asserts WCAG contrast for an element's text or icon against its rendered background. */
export async function expectContrast(
  foreground: Locator,
  background: Locator,
  minimum: number,
  base?: Locator
): Promise<void> {
  const [foregroundColor, backgroundColor, baseColor, opacity] = await Promise.all([
    foreground.evaluate((element) => getComputedStyle(element).color),
    background.evaluate((element) => getComputedStyle(element).backgroundColor),
    base?.evaluate((element) => getComputedStyle(element).backgroundColor),
    foreground.evaluate((element) => Number(getComputedStyle(element).opacity)),
  ]);
  expect(contrastRatio(foregroundColor, backgroundColor, baseColor, opacity)).toBeGreaterThanOrEqual(minimum);
}
