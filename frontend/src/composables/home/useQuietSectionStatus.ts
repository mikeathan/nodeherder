import { computed, type ComputedRef, type Ref } from 'vue';
import type { HomeBlock } from '@/types/home';
import { exposeSemanticName, isBinaryOn } from '@/domain/exposes';
import { freshnessPolicy, reportFreshness } from '@/domain/devices/freshness';
import { findDevice, presentationStatusOf } from '@/composables/useHub';
import { useNow } from '@/composables/useClock';
import { quietSectionBadge, type QuietSectionBadge, type QuietSectionCounts } from '@/domain/home/quiet';
import { QUIET_SAFETY_EXPOSES } from '@/domain/home/quietReading';

/** Section heading data paired with its derived badge. */
export interface QuietSectionStatusView {
  block: HomeBlock;
  badge: QuietSectionBadge | null;
}

/**
 * Derive heading badges for Quiet Grid sections from accepted hub state. Freshness and
 * presentation are read-only; nothing is stored or sent.
 *
 * @param blocks Reactive section blocks in display order.
 * @returns Computed section views with their text/tone badge.
 */
export function useQuietSectionStatus(blocks: Readonly<Ref<readonly HomeBlock[]>>): ComputedRef<QuietSectionStatusView[]> {
  const now = useNow();
  return computed(() =>
    blocks.value.map((block) => ({ block, badge: quietSectionBadge(sectionCounts(block, now.value)) }))
  );
}

function sectionCounts(block: HomeBlock, now: number): QuietSectionCounts {
  const counts: QuietSectionCounts = { total: block.cards.length, alerts: 0, offline: 0, unavailable: 0, open: 0, stale: 0 };
  for (const card of block.cards) {
    if (card.kind !== 'device') continue;
    const device = findDevice(card.device_id);
    const entity = device?.exposes[card.expose];
    if (!device || !entity) {
      counts.unavailable++;
      continue;
    }
    const presentation = presentationStatusOf(device, now);
    if (presentation === 'offline') {
      counts.offline++;
      continue;
    }
    if (presentation !== 'online' && presentation !== 'not-reporting') {
      counts.unavailable++;
      continue;
    }
    if (presentation === 'not-reporting' || reportFreshness(device.last_seen, now, freshnessPolicy(device)) === 'stale') {
      counts.stale++;
    }
    if (presentation === 'online' && entity.type === 'binary' && isBinaryOn(entity)) {
      const semantic = exposeSemanticName(entity);
      if (QUIET_SAFETY_EXPOSES.has(semantic)) counts.alerts++;
      else if (semantic === 'contact') counts.open++;
    }
  }
  return counts;
}
