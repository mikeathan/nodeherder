import type { Expose } from '@/types/device';
import { exposeSemanticName, formatExposeValue } from '@/domain/exposes';
import type { QuietReadingFacts } from './quiet';

/** Binary exposes that represent life-safety conditions and may escalate visually. */
export const QUIET_SAFETY_EXPOSES: ReadonlySet<string> = new Set([
  'smoke',
  'alarm',
  'water_leak',
  'tamper',
  'device_fault',
  'gas',
  'water_leak_alarm',
]);

/**
 * Reading facts for Quiet Grid role resolution from the existing expose metadata.
 *
 * @param expose Accepted device expose.
 * @returns Binary/safety flags, icon kind and whether the formatted value fits the narrow tall tile.
 */
export function quietReadingFacts(expose: Expose): QuietReadingFacts {
  const value = formatExposeValue(expose);
  const semantic = exposeSemanticName(expose);
  return {
    binary: expose.type === 'binary',
    safety: QUIET_SAFETY_EXPOSES.has(semantic),
    // Tall is a short numeric tile (e.g. `83 %`, `179 lx`, `16.6 °C`); enum/text/binary and the
    // missing placeholder never qualify.
    shortValue: expose.type === 'numeric' && value !== '—' && value.length <= 7,
  };
}
