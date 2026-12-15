<script setup lang="ts">
  /*
   * Data & cleanup (spec 059, spec 117): browser-local clears stay here; hub-side
   * maintenance is either performed through a confirmed protected action or linked
   * to its dedicated Settings section so the two scopes are not conflated.
   */
  import { computed, onUnmounted, ref, watch } from 'vue';
  import { store } from '@/store';
  import { get, post } from '@/contracts/api';
  import { useActivityFeed } from '@/composables/useActivityFeed';
  import { useThemeSettings } from '@/composables/useThemeSettings';
  import { confirm } from '@/composables/useConfirm';
  import type { AppNotification } from '@/types/notification.type';
  import type { LogMessageType } from '@/types/console.type';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';

  const activity = useActivityFeed();
  const theme = useThemeSettings();
  const notifications = computed(() => store.getters['notifications/items']() as AppNotification[]);
  const logs = computed(() => store.getters['console/messages']() as LogMessageType[]);
  const offline = computed(() => store.getters['ws/getConnectionStatus'] !== 'connected');

  const historyBusy = ref(false);
  const historyError = ref('');
  const historyMessage = ref('');
  const historyTotals = ref<{ runs: number; automations: number } | null>(null);
  const historySummaryLoading = ref(false);
  const historySummaryError = ref('');
  let historySummaryRequest = 0;
  let historyRefreshTimer: ReturnType<typeof setTimeout> | null = null;
  let disposed = false;

  async function readHistoryCounts(response: Response, message: string): Promise<{ runs: number; automations: number }> {
    let body: unknown;
    try {
      body = await response.json();
    } catch {
      throw new Error(message);
    }
    if (!body || typeof body !== 'object' || Array.isArray(body)) throw new Error(message);
    const counts = body as { runs?: unknown; automations?: unknown };
    if (
      typeof counts.runs !== 'number' || typeof counts.automations !== 'number' ||
      !Number.isInteger(counts.runs) || !Number.isInteger(counts.automations) ||
      counts.runs < 0 || counts.automations < 0
    ) {
      throw new Error(message);
    }
    return { runs: counts.runs, automations: counts.automations };
  }

  /** Load the hub's authoritative totals, including recipes omitted from the inventory. */
  async function loadHistorySummary() {
    if (disposed || offline.value) return;
    const request = ++historySummaryRequest;
    historySummaryLoading.value = true;
    historySummaryError.value = '';
    try {
      const response = await get('automations/history/summary');
      if (!response.ok) {
        let code = '';
        try {
          const body = (await response.json()) as { error?: unknown };
          if (typeof body?.error === 'string') code = body.error;
        } catch {
          // A non-JSON failure still maps to the bounded message below.
        }
        if (code === 'history_unavailable') throw new Error('Automation history is unavailable on this hub.');
        throw new Error('The hub could not load saved run history.');
      }
      const counts = await readHistoryCounts(response, 'The hub returned an invalid run history summary.');
      if (disposed || request !== historySummaryRequest) return;
      historyTotals.value = counts;
    } catch (cause) {
      if (disposed || request !== historySummaryRequest) return;
      historyTotals.value = null;
      historySummaryError.value = cause instanceof Error ? cause.message : 'The hub could not load saved run history.';
    } finally {
      if (!disposed && request === historySummaryRequest) historySummaryLoading.value = false;
    }
  }

  function scheduleHistoryRefresh() {
    if (disposed || offline.value) return;
    if (historyRefreshTimer !== null) clearTimeout(historyRefreshTimer);
    historyRefreshTimer = setTimeout(() => {
      historyRefreshTimer = null;
      void loadHistorySummary();
    }, 250);
  }

  watch(
    offline,
    (isOffline) => {
      if (historyRefreshTimer !== null) {
        clearTimeout(historyRefreshTimer);
        historyRefreshTimer = null;
      }
      if (isOffline) {
        historySummaryRequest += 1;
        historyTotals.value = null;
        historySummaryLoading.value = false;
        historySummaryError.value = '';
        return;
      }
      void loadHistorySummary();
    },
    { immediate: true }
  );

  const summaryRefreshMutations = new Set([
    'automations/appendRun',
    'automations/clearAllHistory',
    'automations/init',
    'automations/delete',
  ]);
  const unsubscribeSummaryEvents = store.subscribe((mutation) => {
    const clearedSnapshot = mutation.type === 'automations/setHistory' &&
      (mutation.payload as { cleared?: boolean } | undefined)?.cleared === true;
    if (summaryRefreshMutations.has(mutation.type) || clearedSnapshot) scheduleHistoryRefresh();
  });
  onUnmounted(() => {
    disposed = true;
    unsubscribeSummaryEvents();
    historySummaryRequest += 1;
    if (historyRefreshTimer !== null) {
      clearTimeout(historyRefreshTimer);
      historyRefreshTimer = null;
    }
  });

  async function clearNotifications() {
    if (!notifications.value.length) return;
    const ok = await confirm({
      title: 'Clear notifications?',
      message: 'Removes every inbox item for this browser. This cannot be undone.',
      confirmLabel: 'Clear notifications',
      danger: true,
    });
    if (ok) store.dispatch('notifications/clear');
  }

  async function clearActivity() {
    if (!activity.entries.value.length) return;
    const ok = await confirm({
      title: 'Clear recent activity?',
      message: 'Removes the in-memory activity list on this tab. Recording stays on.',
      confirmLabel: 'Clear activity',
      danger: true,
    });
    if (ok) activity.clear();
  }

  async function clearLogs() {
    if (!logs.value.length) return;
    const ok = await confirm({
      title: 'Clear the log buffer?',
      message: 'Removes the live log buffer on this tab. Archived files on the hub are untouched.',
      confirmLabel: 'Clear buffer',
      danger: true,
    });
    if (ok) store.commit('console/clear');
  }

  /**
   * Clear all persisted automation run history after confirming its exact scope.
   * The hub broadcasts the reset so open history dialogs converge; recipes and
   * enabled state stay untouched.
   */
  async function clearAutomationHistory() {
    if (offline.value || historyBusy.value) return;
    if (historyRefreshTimer !== null) {
      clearTimeout(historyRefreshTimer);
      historyRefreshTimer = null;
    }
    // Refresh before confirmation so the stated scope reflects any runs that
    // arrived while this section stayed open.
    await loadHistorySummary();
    if (disposed) return;
    const totals = historyTotals.value;
    const runs = totals?.runs ?? 0;
    const automationCount = totals?.automations ?? 0;
    const scope = totals && runs > 0
      ? `Permanently removes ${runs} saved run record${runs === 1 ? '' : 's'} across ${automationCount} automation${automationCount === 1 ? '' : 's'} from this hub. `
      : 'Permanently removes all saved automation run history from this hub. ';
    const ok = await confirm({
      title: 'Clear all automation run history?',
      message: `${scope}This cannot be undone. Automations stay enabled and their rules are untouched.`,
      confirmLabel: 'Clear history',
      danger: true,
    });
    if (!ok) return;
    historyBusy.value = true;
    historyError.value = '';
    historyMessage.value = '';
    try {
      const response = await post('automations/history/clear');
      if (!response.ok) {
        let code = '';
        try {
          const body = (await response.json()) as { error?: unknown };
          if (typeof body?.error === 'string') code = body.error;
        } catch {
          // A non-JSON failure still maps to the bounded message below.
        }
        if (code === 'history_unavailable') throw new Error('Automation history is unavailable on this hub.');
        if (code === 'too_many_requests') throw new Error('Too many clear requests. Wait a moment and try again.');
        throw new Error('The hub could not clear automation history.');
      }
      const { runs: clearedRuns, automations: clearedAutomations } = await readHistoryCounts(
        response,
        'The hub could not clear automation history.'
      );
      historySummaryRequest += 1;
      historySummaryLoading.value = false;
      historySummaryError.value = '';
      historyTotals.value = { runs: 0, automations: 0 };
      historyMessage.value = clearedRuns > 0
        ? `Cleared ${clearedRuns} run record${clearedRuns === 1 ? '' : 's'} across ${clearedAutomations} automation${clearedAutomations === 1 ? '' : 's'}.`
        : 'No automation run history was saved.';
    } catch (cause) {
      historyError.value = cause instanceof Error ? cause.message : 'The hub could not clear automation history.';
    } finally {
      historyBusy.value = false;
    }
  }

  function resetAppearance() {
    theme.reset();
  }
</script>

<template>
  <section class="nh-section" aria-labelledby="cleanup-heading">
    <header class="nh-section-head">
      <h2 id="cleanup-heading">Data &amp; cleanup</h2>
      <p class="nh-help">Clear browser-local data here or manage saved hub-side data in the linked maintenance sections.</p>
    </header>

    <UiCard title="This browser" icon="settingsStorage" :heading-level="3">
      <div class="cleanup-row">
        <div class="cleanup-tx">
          <b>Notifications</b>
          <small>{{ notifications.length }} kept · read state and digest are cleared too.</small>
        </div>
        <UiButton :disabled="!notifications.length" icon="delete" @click="clearNotifications">Clear</UiButton>
      </div>
      <div class="cleanup-row">
        <div class="cleanup-tx">
          <b>Recent activity</b>
          <small>{{ activity.entries.value.length }} events in memory · recording stays {{ activity.enabled.value ? 'on' : 'off' }}.</small>
        </div>
        <UiButton :disabled="!activity.entries.value.length" icon="delete" @click="clearActivity">Clear</UiButton>
      </div>
      <div class="cleanup-row">
        <div class="cleanup-tx">
          <b>Live log buffer</b>
          <small>{{ logs.length }} messages · archived hub files are untouched.</small>
        </div>
        <UiButton :disabled="!logs.length" icon="delete" @click="clearLogs">Clear</UiButton>
      </div>
      <div class="cleanup-row">
        <div class="cleanup-tx">
          <b>Appearance</b>
          <small>Theme, accent, density, rounding and text size for this browser.</small>
        </div>
        <UiButton icon="refresh" @click="resetAppearance">Reset</UiButton>
      </div>
    </UiCard>

    <UiCard title="Hub maintenance" icon="settingsRetention" :heading-level="3">
      <p class="nh-help">Saved hub data stays until you clear it here or in the dedicated maintenance sections.</p>
      <div class="cleanup-row">
        <div class="cleanup-tx">
          <b>Automation run history</b>
          <small v-if="offline">Connect to the hub to view and clear saved run history.</small>
          <small v-else-if="historySummaryLoading && !historyTotals">Loading saved run summary…</small>
          <small v-else-if="historySummaryError">{{ historySummaryError }} You can still clear all saved run history.</small>
          <small v-else-if="historyTotals?.runs">
            {{ historyTotals.runs }} saved run{{ historyTotals.runs === 1 ? '' : 's' }} across {{ historyTotals.automations }} automation{{ historyTotals.automations === 1 ? '' : 's' }} · newest 100 per automation.
          </small>
          <small v-else>No saved run history.</small>
        </div>
        <UiButton
          variant="danger"
          icon="delete"
          :loading="historyBusy"
          :disabled="offline || historyBusy || historySummaryLoading || (historyTotals !== null && historyTotals.runs === 0)"
          @click="clearAutomationHistory">
          Clear history
        </UiButton>
      </div>
      <p v-if="historyError" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ historyError }}</span></p>
      <p v-if="historyMessage" class="nh-alert is-info" role="status"><UiIcon name="check" /><span>{{ historyMessage }}</span></p>
      <p class="nh-help cleanup-links">
        <RouterLink to="/settings?section=storage">Storage &amp; retention</RouterLink> manages metrics and position history, compaction and backups.
        <RouterLink to="/settings?section=logger">Logs &amp; diagnostics</RouterLink> manages archived log files.
      </p>
    </UiCard>
  </section>
</template>

<style scoped>
  .cleanup-row {
    display: flex;
    align-items: center;
    gap: 1rem;
    padding: 0.7rem 0;
    border-bottom: var(--nh-border-w) solid var(--nh-border);
  }
  .cleanup-row:last-child {
    border-bottom: 0;
  }
  .cleanup-tx {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .cleanup-tx b {
    font-size: 0.85rem;
  }
  .cleanup-tx small {
    color: var(--nh-text-muted);
    font-size: 0.76rem;
  }
  .cleanup-links {
    margin-top: 0.5rem;
  }
  @media (max-width: 560px) {
    .cleanup-row {
      align-items: flex-start;
      flex-direction: column;
      gap: 0.4rem;
    }
  }
</style>
