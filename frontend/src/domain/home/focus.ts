import type { Device } from '@/types/device';
import type { HomeBlock, HomeCard } from '@/types/home';
import type { DeviceGroupsLayout } from '@/types/groups';
import { measurementExposes } from '@/domain/exposes';
import { homeSourceKey } from './layout';

/**
 * Expand a Focus block with every measurement reading of devices assigned to its canonical device
 * group, keeping curated Home placements first and appending only missing sources. Unbound or
 * unloaded groups, and the virtual Home section, return the block unchanged.
 *
 * @param block Curated group block being focused.
 * @param layout Accepted canonical device-groups layout, or null when unavailable.
 * @param devices Accepted hub devices.
 * @returns A block whose cards contain the curated placements plus any group-only readings.
 */
export function quietFocusBlock(
  block: HomeBlock,
  layout: DeviceGroupsLayout | null,
  devices: readonly Device[]
): HomeBlock {
  if (!layout) return block;
  const groupId = block.group_id || block.id;
  const seen = new Set(block.cards.map((card) => homeSourceKey(card)));
  const extra: HomeCard[] = [];
  for (const device of devices) {
    if (layout.assignments[device.id] !== groupId) continue;
    for (const expose of measurementExposes(device)) {
      const card: HomeCard = {
        id: `focus:${device.id}:${expose.name}`,
        kind: 'device',
        device_id: device.id,
        expose: expose.name,
        panel: true,
      };
      const source = homeSourceKey(card);
      if (seen.has(source)) continue;
      seen.add(source);
      extra.push(card);
    }
  }
  return extra.length ? { ...block, cards: [...block.cards, ...extra] } : block;
}
