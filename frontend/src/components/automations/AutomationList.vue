<script setup lang="ts">
  /*
   * Automations screen (specs 007, 122, 132, 154): URL-backed Cards / List / Compact views,
   * search, live counts, enable, manual run, history, export, import, copy and delete.
   */
  import { computed, ref, watch } from 'vue';
  import { useRoute, useRouter } from 'vue-router';
  import { RouteName } from '@/types/router';
  import { Automation, AutomationRunSummary } from '@/types/automation.type';
  import { canTriggerManually } from '@/contracts/automations';
  import { automationStatusLabel, describeTriggerParts, enabledRunnableCount, isAutomationUnready } from '@/domain/automation';
  import { automationViewFromQuery, automationViewQuery, type AutomationView } from '@/domain/automation-view';
  import { useAutomations } from '@/composables/useAutomations';
  import { useIntegrationSignalsCatalog } from '@/composables/useIntegrationSignals';
  import { findDevice, useHub } from '@/composables/useHub';
  import { confirm } from '@/composables/useConfirm';
  import { deviceIcon, ICONS } from '@/components/ui/icons';
  import UiPageHeader from '@/components/ui/UiPageHeader.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiEmpty from '@/components/ui/UiEmpty.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import AutomationHistoryDialog from './AutomationHistoryDialog.vue';
  import AutomationImportDialog from './AutomationImportDialog.vue';
  import AutomationViewSwitch from './AutomationViewSwitch.vue';
  import AutomationCardItem from './AutomationCardItem.vue';
  import AutomationListItem from './AutomationListItem.vue';
  import AutomationCompactItem from './AutomationCompactItem.vue';
  import type { AutomationRow } from './automation-row';
  import { downloadAutomations } from '@/services/automation-export';
  import { copyToClipboard } from '@/utils/clipboard.utils';
  import { store } from '@/store';

  const { automations, loaded, setEnabled, remove, run } = useAutomations();
  const { devices } = useHub();
  const integrationSignals = useIntegrationSignalsCatalog();
  const route = useRoute();
  const router = useRouter();
  const query = ref('');
  const historyFor = ref<Automation | null>(null);
  const importOpen = ref(false);

  const hasMany = computed(() => automations.value.length > 4);
  const view = computed<AutomationView>(() => automationViewFromQuery(route.query));
  const viewLabel = computed(() => ({ cards: 'Automation cards', list: 'Automation flow list', compact: 'Automation compact list' })[view.value]);
  const viewItem = computed(() => ({ cards: AutomationCardItem, list: AutomationListItem, compact: AutomationCompactItem })[view.value]);

  // Another tab may delete or re-target the recipe while its history is open.
  watch(automations, (list) => {
    if (historyFor.value && !list.some((automation) => automation.id === historyFor.value!.id)) historyFor.value = null;
  });

  // The search box is only rendered above four automations; clear a stale query if the
  // inventory shrinks under that threshold so the visible items never stay invisibly filtered.
  watch(hasMany, (many) => {
    if (!many) query.value = '';
  });

  const rows = computed<AutomationRow[]>(() => {
    const q = query.value.trim().toLowerCase();
    return [...automations.value]
      .filter((a) => !q || `${a.friendlyname} ${a.description}`.toLowerCase().includes(q))
      .sort((a, b) => a.friendlyname.localeCompare(b.friendlyname, undefined, { sensitivity: 'base' }))
      .map((a) => {
        const device = findDevice(a.id);
        const unready = isAutomationUnready(a);
        const runnable = !unready && a.triggers?.length === 1 && canTriggerManually(a.triggers[0]) ? a.triggers[0] : null;
        const runSummary = store.getters['automations/runSummary'](a.id) as AutomationRunSummary | undefined;
        const failed = runSummary?.failures ?? 0;
        const parts = describeTriggerParts(a, a.triggers?.[0], findDevice, integrationSignals.catalog.value);
        return {
          automation: a,
          icon: device ? deviceIcon(device) : ICONS.automation,
          when: parts.when,
          then: parts.then,
          more: Math.max(0, (a.triggers?.length ?? 0) - 1),
          scheduled: (a.schedules?.length ?? 0) > 0,
          runnable,
          unready,
          runSummary,
          runLabel: failed > 0 ? `Failed ${failed}×` : 'Last run ok',
          runAria: failed > 0
            ? `View run history for ${a.friendlyname}: ${failed} failed run${failed === 1 ? '' : 's'} of ${runSummary?.total ?? failed}`
            : `View run history for ${a.friendlyname}: last run completed (${runSummary?.total ?? 0} run${runSummary?.total === 1 ? '' : 's'})`,
          statusLabel: automationStatusLabel(a),
          statusTone: a.status === 'missing-device' ? ('danger' as const) : ('warn' as const),
          issue: a.issue ?? '',
        };
      });
  });

  const countLabel = computed(() => {
    const total = automations.value.length;
    return rows.value.length === total ? `${total} automations · sorted A–Z` : `${rows.value.length} of ${total} shown`;
  });

  /**
   * Swaps the presentation while keeping the URL as the single view source. The default
   * Cards view removes `view` from the query; unrelated query keys are preserved.
   */
  function setView(next: AutomationView) {
    const nextQuery = automationViewQuery(route.query, next);
    if (nextQuery.view === route.query.view) return;
    void router.replace({ query: nextQuery, hash: route.hash });
  }

  function exportOne(a: Automation) {
    downloadAutomations([a], { name: `automation-${a.friendlyname}`, devices: devices.value });
  }

  function exportAll() {
    downloadAutomations(automations.value, { devices: devices.value });
  }

  async function copyId(a: Automation) {
    try {
      await copyToClipboard(a.id);
      store.dispatch('alerts/showSuccess', 'Automation ID copied.');
    } catch {
      store.dispatch('alerts/showError', 'Could not copy the automation ID.');
    }
  }

  async function onDelete(a: Automation) {
    const ok = await confirm({ title: `Delete “${a.friendlyname}”?`, message: 'The automation and all its triggers are removed from the hub.', confirmLabel: 'Delete', danger: true });
    if (ok) remove(a.id);
  }
</script>

<template>
  <div>
    <UiPageHeader title="Automations" :subtitle="`${automations.length} automations · ${enabledRunnableCount(automations)} on`">
      <template #actions>
        <UiButton v-if="automations.length" icon="export" @click="exportAll">Export all</UiButton>
        <UiButton icon="import" @click="importOpen = true">Import</UiButton>
        <UiButton variant="primary" icon="add" :to="{ name: RouteName.Creator }">New automation</UiButton>
      </template>
    </UiPageHeader>

    <div class="nh-auto-content">
      <div v-if="automations.length" class="nh-auto-toolbar">
        <label v-if="hasMany" class="nh-auto-search">
          <UiIcon name="search" />
          <span class="sr-only">Search automations</span>
          <input v-model="query" class="nh-input" type="search" placeholder="Search automations" />
        </label>
        <div class="nh-auto-toolbar-end">
          <span v-if="hasMany" class="nh-auto-count" aria-live="polite">{{ countLabel }}</span>
          <AutomationViewSwitch :model-value="view" @update:model-value="setView" />
        </div>
      </div>

      <div v-if="!loaded && !automations.length" class="nh-auto-skeleton" aria-busy="true">
        <div v-for="n in 3" :key="n" class="nh-skel-card"><span class="nh-skel" /><span class="nh-skel" /></div>
      </div>
      <UiEmpty v-else-if="!automations.length" icon="automation" title="No automations yet" text="Automations react to a device change, check conditions, then control other devices.">
        <UiButton variant="primary" icon="add" :to="{ name: RouteName.Creator }">Create an automation</UiButton>
      </UiEmpty>
      <UiEmpty v-else-if="!rows.length" icon="search" title="No automations match" />
      <Transition v-else name="nh-auto-swap" mode="out-in">
        <ul
          :key="view"
          class="nh-auto-list"
          :class="[`is-${view}`, { 'is-many': view === 'cards' && hasMany }]"
          :aria-label="viewLabel">
          <component
            :is="viewItem"
            v-for="r in rows"
            :key="r.automation.id"
            :row="r"
            @toggle="setEnabled(r.automation, $event)"
            @run="run(r.automation, $event)"
            @history="historyFor = r.automation"
            @export="exportOne(r.automation)"
            @copy="copyId(r.automation)"
            @delete="onDelete(r.automation)" />
        </ul>
      </Transition>
    </div>

    <AutomationHistoryDialog v-if="historyFor" :key="historyFor.id" :automation="historyFor" @close="historyFor = null" />
    <AutomationImportDialog v-if="importOpen" @close="importOpen = false" />
  </div>
</template>

<style scoped>
  .nh-auto-content {
    max-width: 72rem;
    container-type: inline-size;
    container-name: nh-automations;
  }
  .nh-auto-toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.55rem 1rem;
    margin-bottom: 0.9rem;
  }
  .nh-auto-search {
    position: relative;
    display: flex;
    align-items: center;
    width: min(26rem, 100%);
    margin: 0;
  }
  .nh-auto-search > .nh-ic {
    position: absolute;
    left: 0.65rem;
    color: var(--nh-text-muted);
  }
  .nh-auto-search .nh-input {
    width: 100%;
    padding-left: 2.2rem;
  }
  .nh-auto-toolbar-end {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 0.45rem 0.85rem;
    margin-left: auto;
    min-width: 0;
  }
  .nh-auto-count {
    color: var(--nh-text-muted);
    font-size: 0.75rem;
    white-space: nowrap;
  }
  .nh-auto-list {
    list-style: none;
    margin: 0;
    padding: 0;
    min-width: 0;
  }
  .nh-auto-list.is-cards {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    align-items: stretch;
    gap: 0.8rem;
  }
  .nh-auto-list.is-cards.is-many {
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 20rem), 1fr));
  }
  .nh-auto-list.is-list {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }
  .nh-auto-list.is-compact {
    background: var(--nh-surface);
    border: var(--nh-border-w) solid transparent;
    border-radius: var(--nh-radius-l);
    box-shadow: var(--nh-shadow-1);
  }
  [data-mode='dark'] .nh-auto-list.is-compact {
    border-color: var(--nh-border);
  }
  .nh-auto-skeleton {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 0.8rem;
  }
  .nh-skel-card {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    padding: 1rem;
    background: var(--nh-surface);
    border-radius: var(--nh-radius-l);
    box-shadow: var(--nh-shadow-1);
  }
  .nh-auto-swap-enter-active,
  .nh-auto-swap-leave-active {
    transition:
      opacity 0.16s ease,
      transform 0.16s ease;
  }
  .nh-auto-swap-enter-from {
    opacity: 0;
    transform: translateY(6px);
  }
  .nh-auto-swap-leave-to {
    opacity: 0;
    transform: translateY(-4px);
  }
  @media (prefers-reduced-motion: reduce) {
    .nh-auto-swap-enter-active,
    .nh-auto-swap-leave-active {
      transition: none;
    }
  }
  @media (max-width: 720px) {
    .nh-auto-list.is-cards,
    .nh-auto-list.is-cards.is-many,
    .nh-auto-skeleton {
      grid-template-columns: minmax(0, 1fr);
    }
    .nh-auto-toolbar {
      flex-direction: column;
      align-items: stretch;
      gap: 0.5rem;
    }
    .nh-auto-search {
      width: 100%;
    }
    .nh-auto-toolbar-end {
      width: 100%;
      justify-content: space-between;
      margin-left: 0;
    }
  }
  @media (max-width: 420px) {
    .nh-auto-toolbar-end {
      flex-direction: column;
      align-items: stretch;
    }
    .nh-auto-count {
      align-self: flex-start;
    }
    .nh-auto-toolbar-end :deep(.nh-view-switch) {
      width: 100%;
    }
    .nh-auto-toolbar-end :deep(.nh-view-switch-btn) {
      flex: 1 1 0;
    }
  }
</style>
