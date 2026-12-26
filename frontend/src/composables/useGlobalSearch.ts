/*
 * Search data adapter for the global palette. Builds navigation candidates from state
 * already owned by the hub/automation/integration modules and the settings registry,
 * and requests existing read-only inventories only when the dialog needs them.
 */
import { computed, onScopeDispose, readonly, ref, watch } from 'vue';
import { store } from '@/store';
import { RouteName } from '@/types/router';
import type { Device } from '@/types/device';
import type { Automation } from '@/types/automation.type';
import type { ConnectionStatusType } from '@/types/connection.type';
import type { ConnectionsState } from '@/store/modules/integrations';
import {
  SETTINGS_GROUP_LABELS,
  SETTINGS_SECTIONS,
  sectionQueryValue,
} from '@/components/hub/settings/sections';
import { deviceIcon, ICONS } from '@/components/ui/icons';
import { resolveProtocol } from '@/domain/devices';
import { integrationTypeIcon, integrationTypeTitle } from '@/domain/integrations/catalog';
import type { GlobalSearchCandidate } from '@/domain/global-search';

/** Observable status of the existing integration catalog/instance read used by search. */
export type GlobalSearchIntegrationState = 'idle' | 'loading' | 'ready' | 'error';
/** Observable status of the existing automation inventory request used by search. */
export type GlobalSearchAutomationState = 'idle' | 'loading' | 'ready' | 'error';

/** Latest integration store snapshot; readiness also requires `instancesLoaded`, not just a catalog. */
function currentConnections(): ConnectionsState | undefined {
  return (store.state as { integrations?: ConnectionsState }).integrations;
}

function automationDiagnostic(automation: Automation): string {
  if (automation.issue) return automation.issue;
  if (automation.status === 'missing-device') return 'Device missing — cannot run';
  if (automation.status === 'unavailable') return 'Needs attention';
  return '';
}

function describeAutomation(automation: Automation): string {
  return automation.description || automationDiagnostic(automation) || 'Automation';
}

function deviceCandidates(): GlobalSearchCandidate[] {
  const devices = (store.getters['hub/devices'] as Device[] | undefined) ?? [];
  return devices.map((device) => {
    const protocol = resolveProtocol(device.connection_type);
    const exposes = Object.entries(device.exposes ?? {});
    const exposeKeywords = exposes.flatMap(([name, expose]) =>
      expose?.description ? [name, expose.description] : [name]
    );
    return {
      id: device.id,
      category: 'device',
      title: device.friendly_name || device.id,
      description: [protocol.label, device.description].filter(Boolean).join(' · '),
      keywords: [device.id, device.description, protocol.label, ...exposeKeywords],
      icon: deviceIcon(device),
      to: { name: RouteName.DevicePage, params: { id: device.id } },
    };
  });
}

function automationCandidates(): GlobalSearchCandidate[] {
  const automations = (store.getters['automations/listAll']() as Automation[] | undefined) ?? [];
  return automations.map((automation) => ({
    id: automation.id,
    category: 'automation',
    title: automation.friendlyname || automation.id,
    description: describeAutomation(automation),
    keywords: [automation.id, automation.description, automation.status, automationDiagnostic(automation)].filter(
      (value): value is string => typeof value === 'string' && value.length > 0
    ),
    icon: ICONS.automation,
    to: { name: RouteName.Editor, params: { id: automation.id } },
  }));
}

function integrationCandidates(): GlobalSearchCandidate[] {
  const connections = currentConnections();
  const catalog = connections?.catalog ?? null;
  const instances = connections?.instances ?? [];
  return instances.map((instance) => {
    const typeId = instance.provider_key.split('/')[0] || 'integration';
    const providerName = catalog?.providers.find((provider) => provider.key === instance.provider_key)?.name ?? '';
    const typeTitle = integrationTypeTitle(typeId, catalog);
    const title = instance.name || providerName || typeTitle;
    const normalizedTitle = title.toLowerCase();
    const normalizedProvider = providerName.toLowerCase();
    const normalizedType = typeTitle.toLowerCase();
    const description = [
      providerName && normalizedProvider !== normalizedTitle ? providerName : '',
      typeTitle && normalizedType !== normalizedTitle && normalizedType !== normalizedProvider ? typeTitle : '',
      !instance.enabled ? 'Disabled' : '',
    ]
      .filter(Boolean)
      .join(' · ');
    return {
      id: instance.id,
      category: 'integration',
      title,
      description: description || instance.provider_key,
      keywords: [
        instance.id,
        instance.provider_key,
        instance.name,
        providerName,
        typeTitle,
        instance.postcode,
      ],
      icon: ICONS[integrationTypeIcon(typeId)],
      to: { name: RouteName.Integration, params: { id: instance.id } },
    };
  });
}

function pageCandidates(): GlobalSearchCandidate[] {
  return [
    {
      id: 'power',
      category: 'page',
      title: 'Power',
      description: 'Live electricity and recorded consumption',
      keywords: ['power', 'energy', 'electricity', 'consumption', 'watt', 'kwh', 'overview', 'home'],
      icon: ICONS.power,
      to: { name: RouteName.GroupDashboard, query: { lens: 'power' } },
    },
  ];
}

function settingCandidates(): GlobalSearchCandidate[] {
  return SETTINGS_SECTIONS.map((section) => {
    const query = sectionQueryValue(section);
    return {
      id: section.id,
      category: 'setting',
      title: section.title,
      description: `${SETTINGS_GROUP_LABELS[section.group]} settings`,
      keywords: [section.id, section.title, SETTINGS_GROUP_LABELS[section.group]],
      icon: ICONS[section.icon],
      to: query ? { name: RouteName.Settings, query: { section: query } } : { name: RouteName.Settings },
    };
  });
}

/**
 * Global palette data and lifecycle adapter.
 *
 * Builds candidates reactively from existing frontend state and exposes existing load
 * actions only while the palette is active: `loadAutomations` when connected without an
 * inventory, and `integrations/load` when the catalog or instance list has not been loaded.
 * Closing/disposing aborts pending integration reads and late replies cannot mutate state.
 * No data is persisted.
 *
 * @returns Reactive candidates/status flags plus `start`/`stop` lifecycle controls.
 */
export function useGlobalSearch() {
  const active = ref(false);
  const integrationState = ref<GlobalSearchIntegrationState>('idle');
  const automationState = ref<GlobalSearchAutomationState>('idle');
  let integrationController: AbortController | null = null;
  let automationRequest = 0;

  const connectionStatus = computed(
    () => store.getters['ws/getConnectionStatus'] as ConnectionStatusType
  );
  const connected = computed(() => connectionStatus.value === 'connected');
  const automationsInitialized = computed(
    () => store.getters['automations/initialized']() as boolean
  );
  const integrationsUnavailable = computed(
    () => currentConnections()?.catalog?.available === false
  );
  const integrationsLoaded = computed(() => {
    const connections = currentConnections();
    return Boolean(connections?.catalog && connections.instancesLoaded);
  });
  const automationsLoading = computed(
    () => active.value && automationState.value === 'loading'
  );

  const candidates = computed<GlobalSearchCandidate[]>(() => [
    ...deviceCandidates(),
    ...automationCandidates(),
    ...integrationCandidates(),
    ...pageCandidates(),
    ...settingCandidates(),
  ]);

  function requestAutomations() {
    if (!active.value || !connected.value || automationsInitialized.value) return;
    if (automationState.value === 'loading') return;
    // stop() and newer requests increment the token so stale automation replies are ignored.
    const request = ++automationRequest;
    automationState.value = 'loading';
    void store.dispatch('ws/request', { event: 'loadAutomations' }).then((accepted: boolean) => {
      if (!active.value || automationRequest !== request) return;
      automationState.value = accepted === true || automationsInitialized.value ? 'ready' : 'error';
    });
  }

  function requestIntegrations() {
    if (!active.value) return;
    if (integrationsLoaded.value) {
      integrationController?.abort();
      integrationController = null;
      integrationState.value = 'ready';
      return;
    }
    if (integrationState.value === 'loading') return;
    integrationController?.abort();
    const request = new AbortController();
    integrationController = request;
    integrationState.value = 'loading';
    void store.dispatch('integrations/load', request.signal).then(
      () => {
        if (integrationController !== request || request.signal.aborted) return;
        integrationController = null;
        integrationState.value = integrationsLoaded.value ? 'ready' : 'error';
      },
      () => {
        if (integrationController !== request || request.signal.aborted) return;
        integrationController = null;
        integrationState.value = integrationsLoaded.value ? 'ready' : 'error';
      }
    );
  }

  /** Activates the palette, requests unloaded read-only sources, and starts status tracking. */
  function start() {
    active.value = true;
    if (automationsInitialized.value) automationState.value = 'ready';
    else requestAutomations();
    requestIntegrations();
  }

  /** Closes the palette's active lifecycle, aborts pending integration reads and clears loading state. */
  function stop() {
    active.value = false;
    automationRequest += 1;
    if (automationState.value === 'loading') automationState.value = 'idle';
    integrationController?.abort();
    integrationController = null;
    if (integrationState.value === 'loading') integrationState.value = 'idle';
  }

  watch(connectionStatus, (status) => {
    if (active.value && status === 'connected') requestAutomations();
  });
  watch(automationsInitialized, (initialized) => {
    if (active.value && initialized) automationState.value = 'ready';
  });
  watch(integrationsLoaded, (loaded) => {
    if (!loaded || !active.value || integrationState.value === 'ready') return;
    integrationController?.abort();
    integrationController = null;
    integrationState.value = 'ready';
  });
  onScopeDispose(stop);

  return {
    /** Reactive navigation candidates with source ownership/status already applied. */
    candidates,
    /** Read-only existing integration read lifecycle status. */
    integrationState: readonly(integrationState),
    /** Read-only automation inventory request lifecycle status. */
    automationState: readonly(automationState),
    /** True while the active palette is waiting for its automation inventory request. */
    automationsLoading,
    /** True when the loaded catalog reports integrations overall unavailable. */
    integrationsUnavailable,
    /** True only while the Hub WebSocket reports connected. */
    connected,
    /** Lifecycle controls: call on dialog open/close; idempotent cleanup is owned by the scope. */
    start,
    stop,
  };
}
