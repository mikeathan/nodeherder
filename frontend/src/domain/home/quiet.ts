import type { HomeBlock, HomeCard, HomeCardSize } from '@/types/home';
import { isHomeIntegrationCard } from './cards';

/** Visual role a Home placement takes in Quiet Grid sections. Independent of array position. */
export type QuietCardRole =
  | HomeCardSize
  | 'status'
  | 'safety'
  | 'integration'
  | 'presence'
  | 'presence_overview'
  | 'observation';

/** Grid-span state classes shared by read-only sections and the edit surface. */
export interface QuietBlockClasses {
  'is-area': boolean;
  'is-overview': boolean;
  'is-integration': boolean;
}

/**
 * Resolve the shared block-grid classes for one Home block. View and edit surfaces use the same
 * result so a block keeps its column span when switching modes.
 *
 * @param block Home block whose kind and first placement determine the span class.
 * @returns Reactive class map with the named area, overview and integration flags.
 */
export function quietBlockClasses(block: Pick<HomeBlock, 'kind' | 'cards'>): QuietBlockClasses {
  const first = block.cards[0];
  return {
    'is-area': block.kind === 'group',
    'is-overview': block.kind === 'card' && first?.kind === 'presence_overview',
    'is-integration': block.kind === 'card' && !!first && isHomeIntegrationCard(first),
  };
}

/** Reading facts supplied by the caller from `domain/exposes`; absent facts fall back to auto compact. */
export interface QuietReadingFacts {
  binary: boolean;
  /** True for life-safety binary sensors (smoke, alarm, water leak, tamper, fault). */
  safety: boolean;
  /** True when the formatted reading is short enough for the narrow tall tile (e.g. `83 %`). */
  shortValue: boolean;
}

/** Grid footprint and chart eligibility for a resolved role on the 12-column section grid. */
export interface QuietRoleFootprint {
  columns: number;
  rows: 1 | 2;
  chart: boolean;
}

const FOOTPRINTS: Record<QuietCardRole, QuietRoleFootprint> = {
  featured: { columns: 6, rows: 2, chart: true },
  tall: { columns: 3, rows: 2, chart: false },
  compact: { columns: 6, rows: 1, chart: false },
  wide: { columns: 12, rows: 1, chart: false },
  status: { columns: 6, rows: 1, chart: false },
  safety: { columns: 4, rows: 1, chart: false },
  integration: { columns: 6, rows: 1, chart: false },
  presence: { columns: 12, rows: 1, chart: false },
  presence_overview: { columns: 12, rows: 2, chart: false },
  observation: { columns: 12, rows: 1, chart: false },
};

/**
 * Resolve one placement's Quiet Grid role from its persisted size, block kind and reading facts.
 * Order and index are never inputs. Binary/safety readings never resolve to a chart role; an
 * explicit `tall` silently falls back to compact unless the reading is a short numeric value.
 *
 * @param card Placement being rendered.
 * @param block Owning block; only device cards inside a group may use explicit sizes.
 * @param facts Reading metadata from `domain/exposes`; omitted for non-device or unavailable sources.
 * @returns The role that chooses the card's footprint and visual treatment.
 */
export function quietCardRole(
  card: HomeCard,
  block: Pick<HomeBlock, 'kind'>,
  facts?: QuietReadingFacts
): QuietCardRole {
  if (card.kind === 'presence') return 'presence';
  if (card.kind === 'presence_overview') return 'presence_overview';
  if (card.kind === 'observation') return 'observation';
  if (card.kind !== 'device') return 'integration';
  if (!facts) return 'compact';
  if (facts.binary) {
    // Safety readings are compact individually; the section composes a trio of safety cards when
    // three or more exist. A featured/wide override never turns a binary sensor into a chart.
    if (card.size === 'wide' && block.kind === 'group') return 'wide';
    return facts.safety ? 'safety' : 'status';
  }
  if (block.kind !== 'group') return 'compact';
  switch (card.size) {
    case 'featured':
      return 'featured';
    case 'wide':
      return 'wide';
    case 'tall':
      return facts.shortValue ? 'tall' : 'compact';
    default:
      return 'compact';
  }
}

/**
 * Footprint for a role on the 12-column section grid. A safety reading uses the narrow vertical
 * tile only when the section has a safety trio; otherwise it falls back to a standard status tile.
 *
 * @param role Resolved Quiet Grid role.
 * @param safetyTrio Whether this card's section has at least three safety readings.
 * @returns Column/row span and whether the role may render a chart.
 */
export function quietRoleFootprint(role: QuietCardRole, safetyTrio = false): QuietRoleFootprint {
  if (role === 'safety' && !safetyTrio) return FOOTPRINTS.status;
  return FOOTPRINTS[role];
}

/**
 * Count safety readings in one block from caller-supplied facts, ignoring placements without facts.
 *
 * @param block Block whose placements are inspected.
 * @param factsFor Lookup returning reading facts for a placement, or undefined when unavailable.
 * @returns Number of safety readings in the block.
 */
export function quietSafetyCount(
  block: Pick<HomeBlock, 'cards'>,
  factsFor: (card: HomeCard) => QuietReadingFacts | undefined
): number {
  return block.cards.filter((card) => {
    const facts = card.kind === 'device' ? factsFor(card) : undefined;
    return facts?.binary === true && facts.safety;
  }).length;
}
