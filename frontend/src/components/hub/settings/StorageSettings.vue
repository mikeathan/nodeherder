<script setup lang="ts">
  /*
   * Storage & retention (spec 059 FR-02): the hub's retention policy and a read-only
   * space report together, so the same numbers are not shown in two sections.
   * Retention saves through the existing `hub/saveHistorySettings` action; usage is read
   * from the existing `GET /system/storage` endpoint.
   */
  import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
  import { store } from '@/store';
  import { get, post } from '@/contracts/api';
  import type { HistorySettingsType } from '@/types/settings.type';
  import type { TimeInterval, TimeUnit } from '@/types/types.type';
  import {
    RETENTION_DEFAULT,
    RETENTION_FIELDS,
    RETENTION_UNITS,
    canPersistRetention,
    isSameRetention,
    parseRetentionInterval,
    retentionValues,
    withRetentionField,
    type RetentionFieldId,
  } from '@/domain/settings/policy';
  import { formatQuantity } from '@/utils/units';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import UiSettingRow from '@/components/ui/UiSettingRow.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiToggle from '@/components/ui/UiToggle.vue';
  import { confirm } from '@/composables/useConfirm';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import {
    BACKUP_RETENTION_MAX,
    BACKUP_RETENTION_MIN,
    discardStagedRestore,
    downloadBackup,
    getBackupStatus,
    saveBackupConfig,
    stageRestoreArchive,
    validateRestoreArchive,
    type BackupStatus,
  } from '@/services/backup.service';

  interface StorageEntry {
    label: string;
    bytes: number;
    retentionDays?: number;
  }

  interface StorageUsage {
    entries: StorageEntry[];
    dataDirBytes: number;
    diskFreeBytes: number;
    diskTotalBytes: number;
    metricsRetentionDays: number;
    positionsRetentionDays: number;
  }

  const INVALID_MESSAGE = 'Enter a whole number of at least one minute, up to one year.';

  const history = computed<HistorySettingsType | undefined>(() => store.getters['hub/history']());
  const values = computed(() => retentionValues(history.value));
  const offline = computed(() => store.getters['ws/getConnectionStatus'] !== 'connected');
  /**
   * Saved policy is unknown until the HTTP snapshot lands: `hub/history` then reports the
   * placeholder config, where both intervals are `0 days`. Editing from that state would
   * send the untouched field as zero, which the hub reads as "keep nothing", so the card
   * stays locked until a full policy is available.
   */
  const ready = computed(() => store.getters['hub/isInitialized']() === true
    && !!history.value
    && canPersistRetention(history.value));
  const retentionLocked = computed(() => offline.value || !ready.value);

  const errors = ref<Partial<Record<RetentionFieldId, string>>>({});

  /** Draft text per field so a rejected value stays visible while the user corrects it. */
  const drafts = ref<Partial<Record<RetentionFieldId, string>>>({});

  const purgeDate = ref('');
  const purgeBusy = ref(false);
  const purgeError = ref('');
  const purgeMessage = ref('');
  const purgeSpatialDate = ref('');
  const purgeSpatialBusy = ref(false);
  const purgeSpatialError = ref('');
  const purgeSpatialMessage = ref('');
  const now = new Date();
  const today = `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, '0')}-${String(now.getDate()).padStart(2, '0')}`;

  const compactBusy = ref(false);
  const compactError = ref('');
  const compactMessage = ref('');
  const compactAllBusy = ref(false);
  const compactAllError = ref('');
  const compactAllMessage = ref('');
  const compactAllResults = ref<Array<{ id: string; label: string; freed: number }>>([]);

  // Backup card state (spec 103). Schedule drafts sync from the status payload
  // on load; reloads after restore actions keep unsaved drafts untouched.
  const backupStatus = ref<BackupStatus | null>(null);
  const backupStatusError = ref('');
  /** Schedule controls stay locked until a status load has succeeded, so an
   *  unknown server-side schedule is never silently overwritten (review). */
  const backupStatusLoaded = ref(false);
  const downloadBusy = ref(false);
  const downloadError = ref('');
  const downloadMessage = ref('');
  const scheduleEnabled = ref(false);
  const retentionText = ref('7');
  const configBusy = ref(false);
  const configError = ref('');
  const configMessage = ref('');
  const restoreFile = ref<File | null>(null);
  const restoreInput = ref<HTMLInputElement | null>(null);
  const restoreBusy = ref(false);
  const restoreError = ref('');
  const restoreMessage = ref('');
  const discardBusy = ref(false);
  const { timezone: hubTimezone } = useHubTimezone();

  /** Formats an RFC3339 UTC instant in the hub timezone for schedule lines. Unparseable values render verbatim rather than throwing. */
  function formatBackupTime(value: string | null): string {
    if (!value) return '';
    const parsed = new Date(value);
    if (Number.isNaN(parsed.getTime())) return value;
    return new Intl.DateTimeFormat(undefined, {
      timeZone: hubTimezone.value,
      dateStyle: 'medium',
      timeStyle: 'short',
    }).format(parsed);
  }

  /** Loads schedule/staged status; optionally syncs the editable drafts from it. */
  async function loadBackupStatus(syncDrafts = false) {
    backupStatusError.value = '';
    try {
      const status = await getBackupStatus();
      backupStatus.value = status;
      backupStatusLoaded.value = true;
      if (syncDrafts) {
        scheduleEnabled.value = status.schedule.enabled;
        retentionText.value = String(status.schedule.retentionCount);
      }
    } catch (cause) {
      backupStatusError.value = (cause as Error).message;
    }
  }

  /** Downloads one live backup; busy/unavailable failures stay inline in the card. */
  async function downloadBackupNow() {
    downloadBusy.value = true;
    downloadError.value = '';
    downloadMessage.value = '';
    try {
      const filename = await downloadBackup();
      downloadMessage.value = `Backup downloaded (${filename}).`;
    } catch (cause) {
      downloadError.value = (cause as Error).message;
    } finally {
      downloadBusy.value = false;
    }
  }

  /** Persists the schedule toggle and retention count after client-side bounds checks. */
  async function saveSchedule() {
    // Number inputs bind as numbers at runtime despite the string ref type.
    const retentionTrimmed = String(retentionText.value).trim();
    const retentionCount = /^\d+$/.test(retentionTrimmed) ? Number.parseInt(retentionTrimmed, 10) : Number.NaN;
    if (!Number.isInteger(retentionCount) || retentionCount < BACKUP_RETENTION_MIN || retentionCount > BACKUP_RETENTION_MAX) {
      configError.value = `Enter a whole number between ${BACKUP_RETENTION_MIN} and ${BACKUP_RETENTION_MAX}.`;
      configMessage.value = '';
      return;
    }
    configBusy.value = true;
    configError.value = '';
    configMessage.value = '';
    try {
      const saved = await saveBackupConfig({ enabled: scheduleEnabled.value, retentionCount });
      scheduleEnabled.value = saved.enabled;
      retentionText.value = String(saved.retentionCount);
      configMessage.value = saved.enabled
        ? `Scheduled backups on — keeping the newest ${saved.retentionCount}.`
        : 'Scheduled backups off.';
      await loadBackupStatus();
    } catch (cause) {
      configError.value = (cause as Error).message;
    } finally {
      configBusy.value = false;
    }
  }

  /** Captures the chosen archive file, then clears the input so reselecting fires again. */
  function onRestoreFileChange(event: Event) {
    const input = event.target as HTMLInputElement;
    restoreFile.value = input.files?.[0] ?? null;
    restoreError.value = '';
    restoreMessage.value = '';
    input.value = '';
  }

  /**
   * Validates the chosen archive, shows its manifest in a danger confirmation,
   * then stages it for the next backend start (never applies it live).
   */
  async function checkAndStageRestore() {
    if (!restoreFile.value) return;
    restoreBusy.value = true;
    restoreError.value = '';
    restoreMessage.value = '';
    try {
      const summary = await validateRestoreArchive(restoreFile.value);
      const ok = await confirm({
        title: 'Restore this backup on the next restart?',
        message:
          `Archive created ${formatBackupTime(summary.createdAt)} (hub version ${summary.appVersion}). ` +
          'When the backend next starts, its databases and configuration replace the current ones; ' +
          'previous contents are kept in rollback directories. Restart the backend yourself to apply it. ' +
          'If a restore is already staged, this replaces it.',
        confirmLabel: 'Stage restore',
        danger: true,
      });
      if (!ok) return;
      await stageRestoreArchive(restoreFile.value);
      restoreFile.value = null;
      restoreMessage.value = 'Restore staged. Restart the backend to apply it, or discard it below.';
      await loadBackupStatus();
    } catch (cause) {
      restoreError.value = (cause as Error).message;
    } finally {
      restoreBusy.value = false;
    }
  }

  /** Discards the staged restore so the next start performs no restore. */
  async function discardStaged() {
    discardBusy.value = true;
    restoreError.value = '';
    restoreMessage.value = '';
    try {
      await discardStagedRestore();
      restoreMessage.value = 'Staged restore discarded.';
      await loadBackupStatus();
    } catch (cause) {
      restoreError.value = (cause as Error).message;
    } finally {
      discardBusy.value = false;
    }
  }

  /**
   * Rewrite the metrics database in place and refresh the usage report. Compaction is
   * non-destructive but pauses reads and writes briefly, so the user confirms it first.
   */
  async function compactDatabase() {
    const ok = await confirm({
      title: 'Compact the metrics database?',
      message: 'This rewrites the metrics file to reclaim free space. Charts and writes pause while the file is rewritten.',
      confirmLabel: 'Compact database',
    });
    if (!ok) return;
    compactBusy.value = true;
    compactError.value = '';
    compactMessage.value = '';
    try {
      const response = await post('system/storage/compact');
      if (!response.ok) throw new Error('The hub could not compact the database.');
      const body = (await response.json()) as { freed: number };
      compactMessage.value = body.freed > 0
        ? `Reclaimed ${formatQuantity(body.freed, 'bytes')}.`
        : 'The database was already compact.';
      await loadUsage();
    } catch (cause) {
      compactError.value = (cause as Error).message;
    } finally {
      compactBusy.value = false;
    }
  }

  /**
   * Permanently deletes stored position-history chunks whose start precedes the chosen
   * local midnight. The hub flushes the recorder first, so the success message is only
   * shown after no buffered pre-cutoff points remain.
   */
  async function purgeSpatialHistory() {
    if (!purgeSpatialDate.value) return;
    const ok = await confirm({
      title: `Delete position history before ${purgeSpatialDate.value}?`,
      message:
        'Recordings that started before local midnight on that date are permanently removed from this hub. ' +
        'A recording crossing that boundary is removed with it. Metrics readings, automations and log files are untouched.',
      confirmLabel: 'Delete position history',
      danger: true,
    });
    if (!ok) return;
    purgeSpatialBusy.value = true;
    purgeSpatialError.value = '';
    purgeSpatialMessage.value = '';
    try {
      const before = new Date(`${purgeSpatialDate.value}T00:00:00`).toISOString();
      const response = await post('spatial/history/purge', { before });
      if (!response.ok) throw new Error('The hub could not delete that position history.');
      purgeSpatialMessage.value = `Position history before ${purgeSpatialDate.value} was deleted.`;
      purgeSpatialDate.value = '';
      await loadUsage();
    } catch (cause) {
      purgeSpatialError.value = (cause as Error).message;
    } finally {
      purgeSpatialBusy.value = false;
    }
  }

  /** Rewrites every supported online database and reports the per-database headroom. */
  async function compactAllDatabases() {
    const ok = await confirm({
      title: 'Compact all databases?',
      message:
        'Rewrites every supported hub database to reclaim free space. Charts, device state and settings stay intact, ' +
        'but reads and writes wait briefly while each database is rewritten.',
      confirmLabel: 'Compact all databases',
    });
    if (!ok) return;
    compactAllBusy.value = true;
    compactAllError.value = '';
    compactAllMessage.value = '';
    compactAllResults.value = [];
    try {
      const response = await post('system/storage/compact/all');
      if (!response.ok) throw new Error('The hub could not compact every database.');
      const body = (await response.json()) as {
        freed?: number;
        results?: Array<{ id: string; label: string; freed: number }>;
      };
      compactAllResults.value = Array.isArray(body.results) ? body.results : [];
      compactAllMessage.value = body.freed && body.freed > 0
        ? `Reclaimed ${formatQuantity(body.freed, 'bytes')} across ${compactAllResults.value.length} databases.`
        : 'The databases were already compact.';
      await loadUsage();
    } catch (cause) {
      compactAllError.value = (cause as Error).message;
    } finally {
      compactAllBusy.value = false;
    }
  }

  async function purgeHistory() {
    if (!purgeDate.value) return;
    const ok = await confirm({
      title: `Delete history before ${purgeDate.value}?`,
      message: 'Readings before local midnight on that date are permanently removed from this hub. Charts and exports cannot reach them again.',
      confirmLabel: 'Delete history',
      danger: true,
    });
    if (!ok) return;
    purgeBusy.value = true;
    purgeError.value = '';
    purgeMessage.value = '';
    try {
      const before = new Date(`${purgeDate.value}T00:00:00`).toISOString();
      const response = await post('history/purge', { before });
      if (!response.ok) throw new Error('The hub could not delete that history.');
      purgeMessage.value = `History before ${purgeDate.value} was deleted.`;
      purgeDate.value = '';
      await loadUsage();
    } catch (cause) {
      purgeError.value = (cause as Error).message;
    } finally {
      purgeBusy.value = false;
    }
  }

  const usage = ref<StorageUsage | null>(null);
  const usageError = ref('');
  const usageLoading = ref(false);

  const unitOptions = RETENTION_UNITS.map((unit) => ({ value: unit.value, label: unit.label }));

  /** Blank until a real policy is known; never render the placeholder's `0 days` as if saved. */
  function fieldValue(field: RetentionFieldId): string {
    if (!ready.value) return '';
    return drafts.value[field] ?? String(values.value[field].value);
  }

  /**
   * Unit shown beside the number. Saving is blocked until a real policy loads, so falling
   * back to the documented default here only affects the disabled loading state.
   */
  function fieldUnit(field: RetentionFieldId): TimeUnit {
    return ready.value ? values.value[field].unit : RETENTION_DEFAULT[field].unit;
  }

  /** Keep the typed text so a rejected value stays visible while the user corrects it. */
  function setDraft(field: RetentionFieldId, text: string) {
    drafts.value = { ...drafts.value, [field]: text };
  }

  /**
   * Persist one field. Invalid input reports an error and sends nothing; an unchanged
   * policy sends nothing either. The saved object is what `hub/history` provides, so an
   * untouched field is never rewritten from display-only values.
   *
   * Refuses while the snapshot is missing: the placeholder config reports both intervals as
   * zero, so a save would silently zero the field the user did not touch.
   */
  function persist(field: RetentionFieldId, interval: TimeInterval) {
    if (retentionLocked.value) return;
    errors.value = { ...errors.value, [field]: '' };
    drafts.value = { ...drafts.value, [field]: undefined };
    const current = history.value ?? RETENTION_DEFAULT;
    const next = withRetentionField(current, field, interval);
    if (isSameRetention(current, next)) return;
    store.dispatch('hub/saveHistorySettings', next);
  }

  /** Commit the typed number with the current unit. */
  function saveValue(field: RetentionFieldId) {
    const interval = parseRetentionInterval(fieldValue(field), fieldUnit(field));
    if (!interval) {
      errors.value = { ...errors.value, [field]: INVALID_MESSAGE };
      return;
    }
    persist(field, interval);
  }

  /** Changing the unit keeps the typed number and re-validates against the new bounds. */
  function saveUnit(field: RetentionFieldId, unit: unknown) {
    if (typeof unit !== 'string') return;
    const interval = parseRetentionInterval(fieldValue(field), unit as TimeUnit);
    if (!interval) {
      errors.value = { ...errors.value, [field]: INVALID_MESSAGE };
      return;
    }
    persist(field, interval);
  }

  /** One in-flight read at a time; the previous request is aborted so a slow reply cannot
   *  overwrite a newer one or write to an unmounted component. */
  let usageRequest: AbortController | null = null;

  async function loadUsage() {
    usageRequest?.abort();
    const controller = new AbortController();
    usageRequest = controller;
    usageLoading.value = true;
    usageError.value = '';
    try {
      const response = await get('/system/storage', { signal: controller.signal });
      if (!response.ok) throw new Error('Storage usage could not be read.');
      usage.value = (await response.json()) as StorageUsage;
    } catch (cause) {
      // An aborted read was superseded or the section left; it must not report an error.
      if (controller.signal.aborted) return;
      usageError.value = (cause as Error).message;
    } finally {
      if (usageRequest === controller) {
        usageRequest = null;
        usageLoading.value = false;
      }
    }
  }

  onMounted(() => {
    void loadUsage();
    void loadBackupStatus(true);
  });
  onBeforeUnmount(() => {
    usageRequest?.abort();
    usageRequest = null;
  });
</script>

<template>
  <section class="nh-section" aria-labelledby="storage-heading">
    <header class="nh-section-head">
      <h2 id="storage-heading">Storage &amp; retention</h2>
      <p class="nh-help">History drives charts and exports. Retention applies to every device on this hub.</p>
    </header>

    <p v-if="offline" class="nh-alert is-warn" role="status">
      <UiIcon name="offline" />
      <span>Connect to the hub to change retention. Usage below is the last reading.</span>
    </p>
    <p v-else-if="!ready" class="nh-muted" role="status">Loading current retention…</p>

    <UiCard title="Retention" icon="settingsRetention" :heading-level="3">
      <UiSettingRow
        v-for="field in RETENTION_FIELDS"
        :key="field.id"
        :label="field.label"
        :help="field.help"
        :for-id="`retention-${field.id}`">
        <input
          :id="`retention-${field.id}`"
          class="nh-input is-num"
          type="number"
          min="1"
          step="1"
          inputmode="numeric"
          :value="fieldValue(field.id)"
          :disabled="retentionLocked"
          :aria-invalid="!!errors[field.id] || undefined"
          :aria-describedby="errors[field.id] ? `retention-${field.id}-err` : undefined"
          @input="setDraft(field.id, ($event.target as HTMLInputElement).value)"
          @change="saveValue(field.id)" />
        <UiSelect
          :model-value="fieldUnit(field.id)"
          :options="unitOptions"
          :label="`${field.label} unit`"
          :disabled="retentionLocked"
          @update:model-value="saveUnit(field.id, $event)" />
        <template #error>
          <p v-if="errors[field.id]" :id="`retention-${field.id}-err`" class="nh-err" role="alert">
            <UiIcon name="error" />{{ errors[field.id] }}
          </p>
        </template>
      </UiSettingRow>
    </UiCard>

    <UiCard title="Delete history" icon="delete" :heading-level="3">
      <p class="nh-help">
        Permanently remove readings before a chosen date. Device settings, automations and archived log files are untouched.
      </p>
      <div class="purge-row">
        <label for="purge-date" class="purge-label">Delete readings before</label>
        <input
          id="purge-date"
          v-model="purgeDate"
          class="nh-input"
          type="date"
          :max="today"
          :disabled="offline || purgeBusy" />
        <UiButton variant="danger" icon="delete" :loading="purgeBusy" :disabled="offline || !purgeDate" @click="purgeHistory">
          Delete history
        </UiButton>
      </div>
      <p v-if="purgeError" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ purgeError }}</span></p>
      <p v-if="purgeMessage" class="nh-alert is-info" role="status"><UiIcon name="check" /><span>{{ purgeMessage }}</span></p>
    </UiCard>

    <UiCard title="Position history" icon="delete" :heading-level="3">
      <p class="nh-help">
        Room positions are kept for 7 days. Delete recordings that started before a chosen date; a recording
        crossing that boundary is removed with it. Metrics readings, automations and log files are untouched.
      </p>
      <div class="purge-row">
        <label for="purge-spatial-date" class="purge-label">Delete position history before</label>
        <input
          id="purge-spatial-date"
          v-model="purgeSpatialDate"
          class="nh-input"
          type="date"
          :max="today"
          :disabled="offline || purgeSpatialBusy" />
        <UiButton
          variant="danger"
          icon="delete"
          :loading="purgeSpatialBusy"
          :disabled="offline || !purgeSpatialDate"
          @click="purgeSpatialHistory">
          Delete position history
        </UiButton>
      </div>
      <p v-if="purgeSpatialError" class="nh-alert is-danger" role="alert">
        <UiIcon name="error" /><span>{{ purgeSpatialError }}</span>
      </p>
      <p v-if="purgeSpatialMessage" class="nh-alert is-info" role="status">
        <UiIcon name="check" /><span>{{ purgeSpatialMessage }}</span>
      </p>
    </UiCard>

    <UiCard title="Maintenance" icon="settingsRetention" :heading-level="3">
      <p class="nh-help">
        Reclaim space left by deleted data. Compaction rewrites database files in place and keeps current readings,
        device state, settings and history. Use the metrics option for a focused rewrite or compact every supported
        database at once.
      </p>
      <div class="backup-row">
        <UiButton icon="refresh" :loading="compactBusy" :disabled="offline || compactBusy || compactAllBusy" @click="compactDatabase">
          Compact database
        </UiButton>
        <UiButton
          icon="settingsRetention"
          :loading="compactAllBusy"
          :disabled="offline || compactBusy || compactAllBusy"
          @click="compactAllDatabases">
          Compact all databases
        </UiButton>
      </div>
      <p v-if="compactError" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ compactError }}</span></p>
      <p v-if="compactMessage" class="nh-alert is-info" role="status"><UiIcon name="check" /><span>{{ compactMessage }}</span></p>
      <p v-if="compactAllError" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ compactAllError }}</span></p>
      <p v-if="compactAllMessage" class="nh-alert is-info" role="status"><UiIcon name="check" /><span>{{ compactAllMessage }}</span></p>
      <ul v-if="compactAllResults.length" class="compact-results">
        <li v-for="result in compactAllResults" :key="result.id">
          <span>{{ result.label }}</span>
          <span class="nh-muted">{{ formatQuantity(result.freed, 'bytes') }} reclaimed</span>
        </li>
      </ul>
    </UiCard>

    <UiCard title="Backup" icon="download" :heading-level="3">
      <p class="nh-help">
        Download a snapshot of this hub's databases and configuration, or keep scheduled backups
        every 24 hours. Restoring happens at the next backend start — the hub never swaps live data.
      </p>
      <p v-if="backupStatusError" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ backupStatusError }}</span></p>
      <p v-else-if="backupStatus?.stagedRestore.failedCount" class="nh-alert is-danger" role="alert">
        <UiIcon name="error" />
        <span>
          A staged restore failed at the last startup and was quarantined ({{ backupStatus.stagedRestore.failedCount }}).
          The hub started on its existing data — see the hub log for details.
        </span>
      </p>
      <p v-if="backupStatus?.stagedRestore.present" class="nh-alert is-warn" role="status">
        <UiIcon name="warn" />
        <span>A restore is staged and will apply at the next backend restart. Discard it if you no longer want that.</span>
      </p>

      <div class="backup-row">
        <UiButton icon="download" :loading="downloadBusy" :disabled="offline || downloadBusy" @click="downloadBackupNow">
          Download backup
        </UiButton>
      </div>
      <p v-if="downloadError" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ downloadError }}</span></p>
      <p v-if="downloadMessage" class="nh-alert is-info" role="status"><UiIcon name="check" /><span>{{ downloadMessage }}</span></p>

      <UiSettingRow label="Scheduled backups" help="One backup every 24 hours into the hub data directory." for-id="backup-schedule">
        <UiToggle v-model="scheduleEnabled" label="Scheduled backups" :disabled="offline || configBusy || !backupStatusLoaded" />
      </UiSettingRow>
      <UiSettingRow label="Backups to keep" help="Newest scheduled archives retained; older ones are deleted." for-id="backup-retention">
        <input
          id="backup-retention"
          v-model="retentionText"
          class="nh-input is-num"
          type="number"
          :min="BACKUP_RETENTION_MIN"
          :max="BACKUP_RETENTION_MAX"
          step="1"
          inputmode="numeric"
          :disabled="offline || configBusy || !backupStatusLoaded || !scheduleEnabled"
          :aria-invalid="!!configError || undefined" />
      </UiSettingRow>
      <div class="backup-row">
        <UiButton icon="check" :loading="configBusy" :disabled="offline || configBusy || !backupStatusLoaded" @click="saveSchedule">
          Save schedule
        </UiButton>
      </div>
      <p v-if="configError" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ configError }}</span></p>
      <p v-if="configMessage" class="nh-alert is-info" role="status"><UiIcon name="check" /><span>{{ configMessage }}</span></p>
      <dl v-if="backupStatus" class="nh-kv">
        <dt>Scheduled archives</dt>
        <dd>{{ backupStatus.schedule.scheduledCount }}</dd>
        <template v-if="backupStatus.schedule.lastRunAt">
          <dt>Last run</dt>
          <dd>{{ formatBackupTime(backupStatus.schedule.lastRunAt) }}</dd>
        </template>
        <template v-if="backupStatus.schedule.nextRunAt">
          <dt>Next run</dt>
          <dd>{{ formatBackupTime(backupStatus.schedule.nextRunAt) }}</dd>
        </template>
        <template v-if="backupStatus.schedule.lastError">
          <dt>Last error</dt>
          <dd>{{ backupStatus.schedule.lastError }}</dd>
        </template>
      </dl>

      <div class="backup-row">
        <input
          ref="restoreInput"
          class="sr-only"
          type="file"
          accept=".tar.gz,application/gzip"
          aria-label="Backup archive file"
          @change="onRestoreFileChange" />
        <UiButton icon="import" :disabled="offline || restoreBusy" @click="restoreInput?.click()">
          Choose backup file
        </UiButton>
        <span v-if="restoreFile" class="nh-muted">{{ restoreFile.name }}</span>
        <UiButton
          variant="danger"
          icon="run"
          :loading="restoreBusy"
          :disabled="offline || restoreBusy || !restoreFile"
          @click="checkAndStageRestore">
          Check and stage restore
        </UiButton>
        <UiButton
          v-if="backupStatus?.stagedRestore.present"
          variant="ghost"
          icon="delete"
          :loading="discardBusy"
          :disabled="offline || discardBusy"
          @click="discardStaged">
          Discard staged restore
        </UiButton>
      </div>
      <p v-if="restoreError" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ restoreError }}</span></p>
      <p v-if="restoreMessage" class="nh-alert is-info" role="status"><UiIcon name="check" /><span>{{ restoreMessage }}</span></p>
    </UiCard>

    <UiCard title="Usage" icon="settingsUsage" :heading-level="3">
      <template #tools>
        <UiButton size="sm" variant="ghost" icon="refresh" :loading="usageLoading" @click="loadUsage">Refresh</UiButton>
      </template>
      <p v-if="usageError" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ usageError }}</span></p>
      <p v-else-if="usageLoading && !usage" class="nh-muted" role="status">Reading storage usage…</p>
      <p v-else-if="!usage || !usage.entries.length" class="nh-muted">No storage is in use yet.</p>
      <dl v-else class="nh-kv">
        <template v-for="entry in usage.entries" :key="entry.label">
          <dt>{{ entry.label }}</dt>
          <dd>
            {{ formatQuantity(entry.bytes, 'bytes') }}
            <span v-if="entry.retentionDays" class="nh-muted">· {{ entry.retentionDays }} day retention</span>
          </dd>
        </template>
        <dt>Data directory</dt>
        <dd>{{ formatQuantity(usage.dataDirBytes, 'bytes') }}</dd>
        <template v-if="usage.diskTotalBytes">
          <dt>Disk</dt>
          <dd class="nh-muted">
            {{ formatQuantity(usage.diskFreeBytes, 'bytes') }} free of {{ formatQuantity(usage.diskTotalBytes, 'bytes') }}
          </dd>
        </template>
      </dl>
    </UiCard>
  </section>
</template>

<style scoped>
  .backup-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--nh-space);
    margin: var(--nh-space) 0;
  }
  .compact-results {
    list-style: none;
    margin: 0.5rem 0 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.8rem;
  }
  .compact-results li {
    display: flex;
    justify-content: space-between;
    gap: 0.75rem;
  }
</style>
