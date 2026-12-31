import type { HistorySeries } from '@/domain/history/types';

/** Shared viewBox size for Quiet card sparklines (SVG user units). */
export const QUIET_SPARKLINE_WIDTH = 160;
/** Shared viewBox height for Quiet card sparklines (SVG user units). */
export const QUIET_SPARKLINE_HEIGHT = 48;

/**
 * Convert an accepted numeric history series into SVG polyline coordinates for a compact
 * sparkline. Missing/non-numeric points are skipped; fewer than two numeric points yields empty
 * output so the card degrades to value-only instead of drawing a fake trend.
 *
 * @param series Accepted history series for one expose, or undefined when none loaded.
 * @param width SVG viewBox width in user units.
 * @param height SVG viewBox height in user units.
 * @param pad Inner padding in user units.
 * @returns Space-separated `x,y` points, or an empty string when no line can be drawn.
 */
export function quietSparklinePoints(
  series: HistorySeries | undefined,
  width = QUIET_SPARKLINE_WIDTH,
  height = QUIET_SPARKLINE_HEIGHT,
  pad = 3
): string {
  if (!series || series.type !== 'numeric') return '';
  const values = series.data.flatMap((point) =>
    typeof point.value === 'number' && Number.isFinite(point.value) && Number.isFinite(point.timestamp)
      ? [{ value: point.value, timestamp: point.timestamp }]
      : []
  );
  if (values.length < 2) return '';
  const minTime = Math.min(...values.map((point) => point.timestamp));
  const maxTime = Math.max(...values.map((point) => point.timestamp));
  const min = Math.min(...values.map((point) => point.value));
  const max = Math.max(...values.map((point) => point.value));
  const timeSpan = maxTime - minTime || 1;
  const valueSpan = max - min || 1;
  const innerWidth = width - pad * 2;
  const innerHeight = height - pad * 2;
  return values
    .map((point) => {
      const x = pad + ((point.timestamp - minTime) / timeSpan) * innerWidth;
      const y = max === min ? pad + innerHeight / 2 : pad + innerHeight - ((point.value - min) / valueSpan) * innerHeight;
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    })
    .join(' ');
}
