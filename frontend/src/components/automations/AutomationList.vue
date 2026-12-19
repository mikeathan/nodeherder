<script setup lang="ts">
  /* Automations list (spec 007 US-04, spec 122): compact card grid, on/off, run, edit and delete. */
  import { computed, ref, watch } from 'vue';
  import { RouteName } from '@/types/router';
  import { Automation, AutomationRunSummary } from '@/types/automation.type';
  import { canTriggerManually } from '@/contracts/automations';
  import { automationStatusLabel, describeTriggerParts, enabledRunnableCount, isAutomationUnready } from '@/domain/automation';
  import { useAutomations } from '@/composables/useAutomations';
  import { useIntegrationSignalsCatalog } from '@/composables/useIntegrationSignals';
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
  const integrationSignals = useIntegrationSignalsCatalog();
  const query = ref('');
  const historyFor = ref<Automation | null>(null);

  const hasMany = computed(() => automations.value.length > 4);

  // Another tab may delete or re-target the recipe while its history is open.
  watch(automations, (list) => {
    if (historyFor.value && !list.some((automation) => automation.id === historyFor.value!.id)) historyFor.value = null;
  });

  // The search box is only rendered above four automations; clear a stale query if the
  // list shrinks under that threshold so the visible cards never stay invisibly filtered.
  watch(hasMany, (many) => {
    if (!many) query.value = '';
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

  /** Close the card's secondary-action disclosure after a choice. */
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

    <div class="nh-auto-content">
      <div v-if="hasMany" class="nh-auto-toolbar">
        <label class="nh-auto-search">
          <UiIcon name="search" />
          <span class="sr-only">Search automations</span>
          <input v-model="query" class="nh-input" type="search" placeholder="Search automations" />
        </label>
        <span class="nh-auto-count" aria-live="polite">{{ countLabel }}</span>
      </div>

      <div v-if="!loaded && !automations.length" class="nh-auto-list" aria-busy="true">
        <div v-for="n in 3" :key="n" class="nh-card nh-skel-card"><span class="nh-skel" /><span class="nh-skel" /></div>
      </div>
      <UiEmpty v-else-if="!automations.length" icon="automation" title="No automations yet" text="Automations react to a device change, check conditions, then control other devices.">
        <UiButton variant="primary" icon="add" :to="{ name: RouteName.Creator }">Create an automation</UiButton>
      </UiEmpty>
      <UiEmpty v-else-if="!rows.length" icon="search" title="No automations match" />
      <ul v-else class="nh-auto-list" :class="{ 'is-many': hasMany }">
        <li v-for="r in rows" :key="r.automation.id" class="nh-auto" :data-automation="r.automation.id">
          <div class="nh-auto-body">
            <div class="nh-auto-head">
              <RouterLink :to="{ name: RouteName.Editor, params: { id: r.automation.id } }" class="nh-auto-main">
                <span class="nh-auto-ic"><UiIcon :path="r.icon" /></span>
                <b class="nh-auto-name">{{ r.automation.friendlyname }}</b>
              </RouterLink>
              <div v-if="!r.unready" class="nh-auto-enable">
                <span class="nh-auto-state" :class="{ 'is-on': r.automation.enabled }" aria-hidden="true">{{ r.automation.enabled ? 'On' : 'Off' }}</span>
                <UiToggle :model-value="r.automation.enabled" :label="`${r.automation.friendlyname} on`" @update:model-value="setEnabled(r.automation, $event)" />
              </div>
            </div>
            <div class="nh-auto-flow">
              <div class="nh-auto-flow-row">
                <span class="nh-auto-flow-k">WHEN</span>
                <span class="nh-auto-flow-v">{{ r.when }}</span>
              </div>
              <div v-if="r.then" class="nh-auto-flow-row">
                <span class="nh-auto-flow-k">THEN</span>
                <span class="nh-auto-flow-v">{{ r.then }}</span>
              </div>
            </div>
            <p v-if="r.unready && r.issue" class="nh-auto-issue">{{ r.issue }}</p>
          </div>
          <div class="nh-auto-side">
            <div v-if="r.unready || r.scheduled || r.runSummary || r.more" class="nh-auto-meta">
              <UiChip v-if="r.unready" :tone="r.statusTone" icon="warn">{{ r.statusLabel }}</UiChip>
              <span v-if="r.scheduled" class="nh-auto-meta-item"><UiIcon name="schedule" />Scheduled</span>
              <button
                v-if="r.runSummary"
                type="button"
                class="nh-auto-meta-item nh-auto-run"
                :class="r.runSummary.failures > 0 ? 'is-danger' : 'is-ok'"
                :aria-label="r.runAria"
                title="View run history"
                @click="historyFor = r.automation">
                <UiIcon :name="r.runSummary.failures > 0 ? 'error' : 'history'" />
                <span>{{ r.runLabel }}</span>
              </button>
              <span v-if="r.more" class="nh-auto-meta-item is-accent">+{{ r.more }} more trigger{{ r.more === 1 ? '' : 's' }}</span>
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
    </div>

    <AutomationHistoryDialog v-if="historyFor" :key="historyFor.id" :automation="historyFor" @close="historyFor = null" />
  </div>
</template>

<style scoped>
  .nh-auto-content { max-width: 72rem; }
  .nh-auto-toolbar { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.45rem 1rem; margin-bottom: 0.85rem; }
  .nh-auto-search { position: relative; display: flex; align-items: center; width: min(26rem, 100%); margin: 0; }
  .nh-auto-search > .nh-ic { position: absolute; left: 0.65rem; color: var(--nh-text-muted); }
  .nh-auto-search .nh-input { width: 100%; padding-left: 2.2rem; }
  .nh-auto-count { color: var(--nh-text-muted); font-size: 0.75rem; white-space: nowrap; }
  .nh-auto-list { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); align-items: stretch; gap: 0.8rem; }
  .nh-auto-list.is-many { grid-template-columns: repeat(auto-fill, minmax(min(100%, 20rem), 1fr)); }
  .nh-auto { display: flex; flex-direction: column; gap: 0.75rem; min-width: 0; padding: 0.9rem 0.95rem 0.7rem; background: var(--nh-surface); border: var(--nh-border-w) solid transparent; border-radius: var(--nh-radius-l); box-shadow: var(--nh-shadow-1); }
  [data-mode='dark'] .nh-auto { border-color: var(--nh-border); }
  .nh-auto:hover { border-color: var(--nh-border-strong); }
  .nh-auto-body { display: flex; flex-direction: column; gap: 0.65rem; min-width: 0; }
  .nh-auto-head { display: flex; align-items: center; gap: 0.7rem; min-width: 0; }
  .nh-auto-main { display: flex; flex: 1; align-items: center; gap: 0.7rem; min-width: 0; text-decoration: none; }
  .nh-auto-main:hover .nh-auto-name { color: var(--nh-accent); }
  .nh-auto-ic { display: grid; place-items: center; width: 2.35rem; height: 2.35rem; border-radius: var(--nh-radius-m); background: var(--nh-accent-soft); color: var(--nh-accent); flex: none; }
  .nh-auto-name { font-size: 0.96rem; font-weight: 600; line-height: 1.3; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
  .nh-auto-flow { display: flex; flex-direction: column; gap: 0.38rem; padding: 0.65rem 0.75rem; border: var(--nh-border-w) solid color-mix(in srgb, var(--nh-border) 70%, transparent); border-radius: var(--nh-radius-m); background: color-mix(in srgb, var(--nh-surface-2) 60%, transparent); }
  .nh-auto-flow-row { display: grid; grid-template-columns: 2.6rem minmax(0, 1fr); gap: 0.5rem; align-items: baseline; font-size: 0.8rem; line-height: 1.35; }
  .nh-auto-flow-k { font-size: 0.62rem; font-weight: 700; letter-spacing: 0.085em; color: var(--nh-text-muted); }
  .nh-auto-flow-v { min-width: 0; color: color-mix(in srgb, var(--nh-text) 85%, var(--nh-text-muted)); overflow-wrap: anywhere; }
  .nh-auto-issue { margin: 0; color: var(--nh-danger-strong); font-size: 0.8rem; line-height: 1.35; overflow-wrap: anywhere; }
  .nh-auto-side { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 0.75rem; margin-top: auto; min-height: 2rem; }
  .nh-auto-meta { display: flex; flex: 1; flex-wrap: wrap; align-items: center; gap: 0.35rem 0.65rem; min-width: 0; }
  .nh-auto-meta-item { display: inline-flex; align-items: center; gap: 0.28rem; font: 500 0.72rem/1.2 var(--nh-font-ui); color: var(--nh-text-muted); white-space: nowrap; }
  .nh-auto-meta-item .nh-ic { width: 0.95rem; height: 0.95rem; }
  .nh-auto-meta-item.is-accent { color: var(--nh-accent-strong); }
  .nh-auto-meta-item.is-accent .nh-ic { color: var(--nh-accent); }
  .nh-auto-run { border: 0; background: none; padding: 0; cursor: pointer; }
  .nh-auto-run.is-ok .nh-ic { color: var(--nh-ok); }
  .nh-auto-run.is-danger { color: var(--nh-danger-strong); }
  .nh-auto-run.is-danger .nh-ic { color: var(--nh-danger); }
  .nh-auto-run:hover { color: var(--nh-text); }
  .nh-auto-run.is-danger:hover { color: var(--nh-danger-strong); }
  .nh-auto-run:focus-visible { outline: 2px solid var(--nh-focus); outline-offset: 2px; }
  .nh-auto-enable { display: inline-flex; align-items: center; gap: 0.5rem; flex: none; }
  .nh-auto-state { min-width: 1.8rem; text-align: right; font-size: 0.8rem; font-weight: 600; color: var(--nh-text-muted); }
  .nh-auto-state.is-on { color: var(--nh-accent-strong); }
  .nh-auto-actions { display: flex; align-items: center; gap: 0.4rem; margin-left: auto; flex: none; }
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
  .nh-skel-card { display: flex; flex-direction: column; gap: 0.6rem; padding: 1rem; margin-top: 0; }
  .nh-auto-list .nh-skel-card + .nh-skel-card { margin-top: 0; }
  @media (pointer: coarse) {
    .nh-auto-actions :deep(.nh-btn.is-sm) { min-width: var(--nh-touch-h); min-height: var(--nh-touch-h); }
    .nh-auto-run { min-height: var(--nh-touch-h); }
    .nh-auto-enable { min-height: var(--nh-touch-h); }
  }
  @media (max-width: 720px) {
    .nh-auto-list,
    .nh-auto-list.is-many { grid-template-columns: minmax(0, 1fr); }
    .nh-auto-toolbar { flex-direction: column; align-items: stretch; gap: 0.35rem; }
    .nh-auto-search { width: 100%; }
    .nh-auto-count { align-self: flex-start; }
  }
</style>
