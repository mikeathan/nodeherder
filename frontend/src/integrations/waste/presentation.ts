import { markRaw, defineAsyncComponent } from 'vue';
const WasteResults = defineAsyncComponent(() => import('./Results.vue'));
import { wasteWidget, wasteIcon } from './widget';
import { wasteHelp } from './help';

import type {
  IntegrationPresenter,
  IntegrationSourcePresentation as HomeSourcePresentation,
  IntegrationResource,
  IntegrationTilePresentation,
  SourceRow,
} from '../types';
import type { ConnectionInstance } from '@/types/integrations';
import {
  presentWasteSchedule,
  wasteServiceDateLabel,
  type WasteSchedulePresentation,
  type WasteServiceCard,
} from '@/domain/integrations/waste-schedule';
import { connectionStatus } from './status';
type ResourceContext = Pick<HomeSourcePresentation, 'origin' | 'status' | 'checked' | 'warning' | 'error'>;

function resourceContext(instance: ConnectionInstance, schedule: WasteSchedulePresentation): ResourceContext {
  return {
    origin: instance.name,
    status: connectionStatus(instance, [schedule], true),
    checked: schedule.checkedLabel,
    warning: !instance.enabled || Boolean(instance.last_error) || schedule.freshness !== 'fresh',
    error: Boolean(instance.last_error),
  };
}

function collectionRow(service: WasteServiceCard): SourceRow {
  return {
    id: service.service_id,
    title: service.title,
    value: wasteServiceDateLabel(service),
    colour: service.bin_colour,
    icon: wasteIcon('waste_service', service.bin_colour),
  };
}

/** Compact summary tile for old/existing summary placements: next collection only. */
function summaryTile(label: string, schedule: WasteSchedulePresentation): IntegrationTilePresentation {
  const next = schedule.cards[0];
  if (!next)
    return { label, value: 'No dates', accent: 'info' };
  return {
    label,
    value: wasteServiceDateLabel(next),
    note: next.title,
    accent: 'info',
  };
}

/** Compact tile for one bin service; the earliest upcoming collection gets the Next chip. */
function serviceTile(service: WasteServiceCard, next: boolean): IntegrationTilePresentation {
  return {
    label: service.title,
    value: wasteServiceDateLabel(service),
    accent: 'info',
    ...(next ? { tag: { label: 'Next', tone: 'accent' as const } } : {}),
  };
}

function summaryPresentation(
  instanceId: string,
  postcode: string,
  schedule: WasteSchedulePresentation,
  context: ResourceContext
): HomeSourcePresentation {
  return {
    ...context,
    reference: { kind: 'waste_summary', instance_id: instanceId, resource_id: schedule.resource_id },
    title: context.origin,
    selectable: false,
    value: 'Collection schedule',
    origin: postcode || 'Collection schedule',
    pickerLabel: context.origin + ' · complete schedule',
    colour: null,
    rows: schedule.cards.map(collectionRow),
    tile: summaryTile(context.origin, schedule),
  };
}

function servicePresentation(
  instanceId: string,
  postcode: string,
  resourceId: string,
  service: WasteServiceCard,
  context: ResourceContext,
  next: boolean
): HomeSourcePresentation {
  return {
    ...context,
    reference: {
      kind: 'waste_service',
      instance_id: instanceId,
      resource_id: resourceId,
      service_id: service.service_id,
    },
    title: service.title,
    value: wasteServiceDateLabel(service),
    origin: postcode || 'Collection schedule',
    colour: service.bin_colour,
    rows: [],
    tile: serviceTile(service, next),
  };
}

function sources(instance: ConnectionInstance, resource: IntegrationResource): HomeSourcePresentation[] {
  if (resource.contract_version !== 'waste_schedule/v1') return [];
  const schedule = presentWasteSchedule(resource),
    context = resourceContext(instance, schedule);
  const nextId = schedule.cards.find((service) => service.nextDateISO != null)?.service_id;
  return [
    summaryPresentation(instance.id, instance.postcode, schedule, context),
    ...schedule.cards.map((service) =>
      servicePresentation(instance.id, instance.postcode, schedule.resource_id, service, context, service.service_id === nextId)
    ),
  ];
}
/** Waste owns its reference types, source summaries, icons and results component. */
export const wastePresenter: IntegrationPresenter = {
  setup: () => ({
    title: 'Set up bin collections',
    sectionTitle: 'Your address',
    defaultName: 'Bin collections',
    searchLabel: 'Postcode',
    searchPlaceholder: 'For example S8 9ED',
    noResults: 'No address was found for this postcode. Check it and try again.',
    searchButton: 'Find address',
    choiceLabel: 'Choose your address',
    choicePlaceholder: 'Select an address',
    searchMaxLength: 10,
    autocomplete: 'postal-code',
    notice:
      'The provider receives your postcode and selected address to retrieve collection dates. Refresh manually or use the saved schedule.',
  }),
  contractVersion: 'waste_schedule/v1',
  integrationType: 'waste_collection',
  help: wasteHelp,
  widget: wasteWidget,
  sourceKinds: {
    waste_summary: { title: 'Bin collections', requiresService: false },
    waste_service: { title: 'Collection date', requiresService: true },
  },
  sources,
  icon: wasteIcon,
  results: markRaw(WasteResults),
};
