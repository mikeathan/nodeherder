<script setup lang="ts">
  /* Automations list (spec 007 US-04): summary sentence, on/off, run, edit and delete. */
  import { computed, ref, watch } from 'vue';
  import { RouteName } from '@/types/router';
  import { Automation, AutomationRunSummary } from '@/types/automation.type';
  import { canTriggerManually } from '@/contracts/automations';
  import { automationStatusLabel, describeTrigger, enabledRunnableCount, isAutomationUnready } from '@/domain/automation';
  import { useAutomations } from '@/composables/useAutomations';
  import { findDevice } from '@/composables/useHub';
  import { confirm } from '@/composables/useConfirm';
  import { deviceIcon, ICONS } from '@/components/ui/icons';
  import UiPageHeader from '@/components/ui/UiPageHeader.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiEmpty from '@/components/ui/UiEmpty.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiToggle from '@/components/ui/UiToggle.vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import AutomationHistoryDialog from './AutomationHistoryDialog.vue';
  import { downloadAutomations } from '@/services/automation-export';
  import { copyToClipboard } from '@/utils/clipboard.utils';
  import { store } from '@/store';

  const { automations, loaded, setEnabled, remove, run } = useAutomations();
  const query = ref('');
  const historyFor = ref<Automation | null>(null);

  // Another tab may delete or re-target the recipe while its history is open.
  watch(automations, (list) => {
    if (historyFor.value && !list.some((automation) => automation.id === historyFor.value!.id)) historyFor.value = null;
  });

  const rows = computed(() => {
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
        return {
          automation: a,
          icon: device ? deviceIcon(device) : ICONS.automation,
          deviceName: device?.friendly_name ?? (a.status === 'missing-device' ? 'Source device missing' : 'Device not found'),
          summary: describeTrigger(a, a.triggers?.[0], findDevice),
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

  function exportOne(a: Automation) {
    downloadAutomations([a], `automation-${a.friendlyname}`);
  }

  function exportAll() {
    downloadAutomations(automations.value);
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

  /** Close the row's secondary-action disclosure after a choice. */
  function closeActions(event: Event) {
    (event.currentTarget as HTMLElement).closest('details')?.removeAttribute('open');
  }
</script>

<template>
  <div>
    <UiPageHeader title="Automations" :subtitle="`${automations.length} automations · ${enabledRunnableCount(automations)} on`">
      <template #actions>
        <UiButton v-if="automations.length" icon="export" @click="exportAll">Export all</UiButton>
        <UiButton variant="primary" icon="add" :to="{ name: RouteName.Creator }">New automation</UiButton>
      </template>
    </UiPageHeader>

    <label v-if="automations.length > 4" class="nh-auto-search">
      <UiIcon name="search" />
      <span class="sr-only">Search automations</span>
      <input v-model="query" class="nh-input" type="search" placeholder="Search automations" />
    </label>

    <div v-if="!loaded && !automations.length" class="nh-auto-list" aria-busy="true">
      <div v-for="n in 3" :key="n" class="nh-card nh-skel-card"><span class="nh-skel" /><span class="nh-skel" /></div>
    </div>
    <UiEmpty v-else-if="!automations.length" icon="automation" title="No automations yet" text="Automations react to a device change, check conditions, then control other devices.">
      <UiButton variant="primary" icon="add" :to="{ name: RouteName.Creator }">Create an automation</UiButton>
    </UiEmpty>
    <UiEmpty v-else-if="!rows.length" icon="search" title="No automations match" />
    <ul v-else class="nh-auto-list">
      <li v-for="r in rows" :key="r.automation.id" class="nh-auto" :data-automation="r.automation.id">
        <div class="nh-auto-body">
          <RouterLink :to="{ name: RouteName.Editor, params: { id: r.automation.id } }" class="nh-auto-main">
            <span class="nh-auto-ic"><UiIcon :path="r.icon" /></span>
            <span class="nh-auto-t">
              <b class="nh-auto-name">{{ r.automation.friendlyname }}</b>
              <small>{{ r.automation.description || r.deviceName }}</small>
              <small v-if="r.unready && r.issue" class="nh-auto-issue">{{ r.issue }}</small>
              <span class="nh-auto-sum">{{ r.summary }}<em v-if="r.more"> +{{ r.more }} more trigger{{ r.more === 1 ? '' : 's' }}</em></span>
            </span>
          </RouterLink>
          <div v-if="r.unready || r.scheduled || r.runSummary" class="nh-auto-meta">
            <UiChip v-if="r.unready" :tone="r.statusTone" icon="warn">{{ r.statusLabel }}</UiChip>
            <UiChip v-if="r.scheduled" icon="schedule" tone="info">Scheduled</UiChip>
            <button
              v-if="r.runSummary"
              type="button"
              class="nh-chip nh-run-chip"
              :class="r.runSummary.failures > 0 ? 'is-danger' : 'is-muted'"
              :aria-label="r.runAria"
              title="View run history"
              @click="historyFor = r.automation">
              <UiIcon :name="r.runSummary.failures > 0 ? 'error' : 'history'" />
              <span>{{ r.runLabel }}</span>
            </button>
          </div>
        </div>
        <div class="nh-auto-side">
          <div v-if="!r.unready" class="nh-auto-enable">
            <span class="nh-auto-state" :class="{ 'is-on': r.automation.enabled }" aria-hidden="true">{{ r.automation.enabled ? 'On' : 'Off' }}</span>
            <UiToggle :model-value="r.automation.enabled" :label="`${r.automation.friendlyname} on`" @update:model-value="setEnabled(r.automation, $event)" />
          </div>
          <div class="nh-auto-actions">
            <UiButton v-if="r.runnable" size="sm" icon="run" @click="run(r.automation, r.runnable.name)">Run</UiButton>
            <details class="nh-auto-more">
              <summary class="nh-btn is-sm is-icon" :aria-label="`More actions for ${r.automation.friendlyname}`" title="More actions">
                <UiIcon name="more" />
              </summary>
              <div class="nh-auto-more-menu">
                <UiButton size="sm" variant="ghost" icon="history" :label="`History for ${r.automation.friendlyname}`" @click="closeActions($event); historyFor = r.automation" />
                <UiButton size="sm" variant="ghost" icon="export" :label="`Export ${r.automation.friendlyname}`" @click="closeActions($event); exportOne(r.automation)" />
                <UiButton size="sm" variant="ghost" icon="copy" :label="`Copy ${r.automation.friendlyname} ID`" @click="closeActions($event); copyId(r.automation)" />
                <UiButton size="sm" variant="ghost" icon="delete" class="is-danger" :label="`Delete ${r.automation.friendlyname}`" @click="closeActions($event); onDelete(r.automation)" />
              </div>
            </details>
          </div>
        </div>
      </li>
    </ul>

    <AutomationHistoryDialog v-if="historyFor" :key="historyFor.id" :automation="historyFor" @close="historyFor = null" />
  </div>
</template>

<style scoped>
  .nh-auto-search { position: relative; display: flex; align-items: center; max-width: 26rem; margin-bottom: var(--nh-space); }
  .nh-auto-search > .nh-ic { position: absolute; left: 0.65rem; color: var(--nh-text-muted); }
  .nh-auto-search .nh-input { width: 100%; padding-left: 2.2rem; }
  .nh-auto-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--nh-gap); }
  .nh-auto { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: center; gap: 0.75rem 1rem; padding: 0.85rem var(--nh-space); background: var(--nh-surface); border: var(--nh-border-w) solid transparent; border-radius: var(--nh-radius-l); box-shadow: var(--nh-shadow-1); }
  [data-mode='dark'] .nh-auto { border-color: var(--nh-border); }
  .nh-auto:hover { border-color: var(--nh-border-strong); }
  .nh-auto-body { display: flex; flex-direction: column; gap: 0.55rem; min-width: 0; }
  .nh-auto-main { display: flex; gap: 0.8rem; align-items: flex-start; text-decoration: none; min-width: 0; }
  .nh-auto-main:hover .nh-auto-name { color: var(--nh-accent); }
  .nh-auto-ic { display: grid; place-items: center; width: 2.3rem; height: 2.3rem; border-radius: var(--nh-radius-m); background: var(--nh-accent-soft); color: var(--nh-accent); flex: none; }
  .nh-auto-t { display: flex; flex-direction: column; min-width: 0; }
  .nh-auto-name { font-size: 0.98rem; line-height: 1.3; }
  .nh-auto-t small { color: var(--nh-text-muted); font-size: 0.8rem; line-height: 1.35; }
  .nh-auto-t small:first-of-type { margin-top: 0.1rem; }
  .nh-auto-issue { overflow-wrap: anywhere; }
  .nh-auto-sum { margin-top: 0.35rem; font-size: 0.85rem; line-height: 1.45; color: var(--nh-text-muted); }
  .nh-auto-sum em { color: var(--nh-accent-strong); font-style: normal; }
  .nh-auto-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem 0.5rem; }
  .nh-auto-side { display: flex; flex-wrap: wrap; align-items: center; justify-content: flex-end; gap: 0.65rem; }
  .nh-auto-enable { display: inline-flex; align-items: center; gap: 0.5rem; }
  .nh-auto-state { min-width: 1.8rem; text-align: right; font-size: 0.8rem; font-weight: 600; color: var(--nh-text-muted); }
  .nh-auto-state.is-on { color: var(--nh-accent-strong); }
  .nh-auto-actions { display: flex; align-items: center; gap: 0.4rem; }
  .nh-run-chip { border: 0; font-family: inherit; cursor: pointer; }
  .nh-run-chip:hover { filter: brightness(0.96); }
  .nh-run-chip:focus-visible { outline: 2px solid var(--nh-focus); outline-offset: 2px; }
  .nh-auto-more { position: relative; }
  .nh-auto-more > summary { list-style: none; }
  .nh-auto-more > summary::-webkit-details-marker { display: none; }
  .nh-auto-more-menu {
    position: absolute;
    right: 0;
    top: calc(100% + 0.35rem);
    z-index: 30;
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    min-width: 10rem;
    padding: 0.4rem;
    background: var(--nh-surface);
    border: var(--nh-border-w) solid var(--nh-border-strong);
    border-radius: var(--nh-radius-m);
    box-shadow: var(--nh-shadow-2);
  }
  .nh-skel-card { display: flex; flex-direction: column; gap: 0.6rem; padding: 1rem; }
  @media (pointer: coarse) {
    .nh-auto-side :deep(.nh-btn.is-sm) { min-width: var(--nh-touch-h); min-height: var(--nh-touch-h); }
    .nh-run-chip { min-height: var(--nh-touch-h); }
    .nh-auto-enable { min-height: var(--nh-touch-h); }
  }
  @media (max-width: 640px) {
    .nh-auto { grid-template-columns: minmax(0, 1fr); align-items: stretch; gap: 0.65rem; }
    .nh-auto-side { justify-content: flex-start; padding-top: 0.65rem; border-top: var(--nh-border-w) solid var(--nh-border); }
    .nh-auto-actions { margin-left: auto; }
  }
</style>
