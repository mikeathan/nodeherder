<script setup lang="ts">
  /*
   * Logs: bounded live stream with local filtering and export. The hub's minimum level in
   * Settings → Logs & diagnostics controls both hub output and the browser stream; the
   * level filter here only narrows the received buffer. Follow only while the user is at
   * the bottom; never steal scroll.
   */
  import { computed, nextTick, onMounted, ref, watch } from 'vue';
  import { store } from '@/store';
  import { RouteName } from '@/types/router';
  import { consoleCleanupService } from '@/services/console-cleanup.service';
  import { downloadTextFile } from '@/services/logs';
  import type { LogMessageType } from '@/types/console.type';
  import type { LoggerSettingsType } from '@/types/settings.type';
  import { formatTimestamp } from '@/utils/date.utils';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import { getConsoleLevelSeverity } from '@/contracts/console';
  import {
    LOG_LEVELS,
    LOG_RENDER_PAGE,
    countLogLevels,
    filterLogMessages,
    logWindow,
    type LogFilter,
  } from '@/domain/logs';
  import Tag from 'primevue/tag';
  import UiPageHeader from '@/components/ui/UiPageHeader.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';

  const { timezone } = useHubTimezone();
  const level = ref<LogFilter['level']>('all');
  const query = ref('');
  const problemsOnly = ref(false);
  const following = ref(true);
  const unseen = ref(0);
  const visibleLimit = ref(LOG_RENDER_PAGE);
  const messageContainer = ref<HTMLDivElement | null>(null);
  /** Set synchronously while a filter change re-runs the derived list. */
  let resettingFilter = false;
  /** Stable per-message DOM keys, independent of the sliding window index. */
  const messageKeyIds = new WeakMap<LogMessageType, number>();
  let nextMessageKey = 1;
  let lastScrollTop = 0;

  function messageKey(message: LogMessageType): number {
    let key = messageKeyIds.get(message);
    if (key === undefined) {
      key = nextMessageKey;
      nextMessageKey += 1;
      messageKeyIds.set(message, key);
    }
    return key;
  }

  onMounted(() => consoleCleanupService.startTimer(store));

  const messages = computed(() => store.getters['console/messages']() as LogMessageType[]);
  const loggerSettings = computed<LoggerSettingsType>(() => store.getters['hub/logger']());
  const levelCounts = computed(() => countLogLevels(messages.value));
  const levelOptions = computed(() => [
    { value: 'all', label: `All levels (${levelCounts.value.all})` },
    ...LOG_LEVELS.map((name) => ({ value: name, label: `${name} (${levelCounts.value[name]})` })),
  ]);
  const filtered = computed(() =>
    filterLogMessages(messages.value, { level: level.value, problemsOnly: problemsOnly.value, query: query.value })
  );
  const windowed = computed(() => logWindow(filtered.value, visibleLimit.value));
  const visible = computed(() => windowed.value.visible);
  const hidden = computed(() => windowed.value.hidden);

  /** Applies one native-select level choice while keeping the typed filter union. */
  function setLevel(value: unknown) {
    if (typeof value === 'string' && (value === 'all' || LOG_LEVELS.includes(value as (typeof LOG_LEVELS)[number]))) {
      level.value = value as LogFilter['level'];
    }
  }

  function scrollToBottom() {
    if (!messageContainer.value) return;
    messageContainer.value.scrollTop = messageContainer.value.scrollHeight;
    lastScrollTop = messageContainer.value.scrollTop;
  }

  /** Follow the live tail again and clear any queued "new messages" indicator. */
  function jumpToLatest() {
    following.value = true;
    unseen.value = 0;
    void nextTick(scrollToBottom);
  }

  // Changing a filter returns to the newest page and resumes following. `flush: 'sync'`
  // ensures `resettingFilter` is set before the filtered-length watcher sees the change.
  watch(
    [level, query, problemsOnly],
    () => {
      visibleLimit.value = LOG_RENDER_PAGE;
      unseen.value = 0;
      following.value = true;
      resettingFilter = true;
      void nextTick(() => {
        resettingFilter = false;
        scrollToBottom();
      });
    },
    { flush: 'sync' }
  );

  // New matching rows only matter when the user is following; otherwise accumulate the
  // count for the jump-to-latest affordance without moving the viewport. Compare row
  // identity rather than array length so the indicator still works once the store's
  // 1,000-message cap starts evicting older rows.
  watch(filtered, (next, previous) => {
    if (resettingFilter) return;
    const prior = new Set(previous ?? []);
    const current = new Set(next);
    let added = 0;
    let removed = 0;
    for (const message of next) {
      if (!prior.has(message)) added += 1;
    }
    for (const message of prior) {
      if (!current.has(message)) removed += 1;
    }
    if (!next.length) {
      unseen.value = 0;
      return;
    }
    if (added > 0) {
      if (following.value) {
        // Re-check after Vue patches rows: pausing before the tick must win
        // over a scroll queued while the stream was still following.
        void nextTick(() => {
          if (following.value) scrollToBottom();
        });
        return;
      }
      unseen.value += added;
    }
    if (removed > added && unseen.value > next.length) {
      unseen.value = next.length;
    }
  });

  function onScroll() {
    const element = messageContainer.value;
    if (!element) return;
    const scrollTop = element.scrollTop;
    const distance = element.scrollHeight - scrollTop - element.clientHeight;
    if (distance < 40) {
      // While following, tolerate small content shifts; while paused, only a
      // downward user scroll that actually reaches the bottom resumes following.
      // Evicting the top row at the cap clamps scrollTop downward without intent.
      if (following.value || (scrollTop > lastScrollTop && distance < 2)) {
        following.value = true;
        unseen.value = 0;
      }
    } else if (following.value) {
      following.value = false;
    }
    lastScrollTop = scrollTop;
  }

  function toggleFollow() {
    if (following.value) {
      following.value = false;
    } else {
      jumpToLatest();
    }
  }

  /** Reveal the next older page while keeping the currently visible rows in place. */
  async function showOlder() {
    const element = messageContainer.value;
    const previousHeight = element?.scrollHeight ?? 0;
    const previousTop = element?.scrollTop ?? 0;
    following.value = false;
    visibleLimit.value += LOG_RENDER_PAGE;
    await nextTick();
    if (element) element.scrollTop = previousTop + (element.scrollHeight - previousHeight);
  }

  function download() {
    const body = filtered.value.map((message) => `${message.timestamp} ${message.level.toUpperCase()} ${message.message}`).join('\n');
    downloadTextFile(`nodeherder-logs-${new Date().toISOString().slice(0, 10)}.log`, body);
  }

  function clearConsole() {
    store.commit('console/clear');
    unseen.value = 0;
    visibleLimit.value = LOG_RENDER_PAGE;
    following.value = true;
    void nextTick(scrollToBottom);
  }
</script>

<template>
  <div>
    <UiPageHeader title="Logs" subtitle="Live messages from the hub. Filtering and export are local to this browser.">
      <template #actions>
        <UiButton icon="settings" :to="{ name: RouteName.Settings, query: { section: 'logger' } }">Log settings</UiButton>
      </template>
    </UiPageHeader>

    <div class="nh-card nh-card-body">
      <div class="nh-log-toolbar">
        <label class="nh-log-search">
          <UiIcon name="search" />
          <span class="sr-only">Search log messages</span>
          <input v-model="query" class="nh-input" type="search" placeholder="Search messages…" />
        </label>
        <UiSelect :model-value="level" :options="levelOptions" label="Filter by level" class="nh-log-level" @update:model-value="setLevel" />
        <UiButton
          :variant="problemsOnly ? 'primary' : 'default'"
          icon="warn"
          :aria-pressed="problemsOnly"
          @click="problemsOnly = !problemsOnly">
          Problems
        </UiButton>
        <UiButton :variant="following ? 'default' : 'primary'" :icon="following ? 'pause' : 'run'" :aria-pressed="!following" @click="toggleFollow">
          {{ following ? 'Follow' : 'Paused' }}
        </UiButton>
        <UiButton icon="download" @click="download">Download</UiButton>
        <UiButton icon="delete" variant="ghost" @click="clearConsole">Clear</UiButton>
      </div>

      <div ref="messageContainer" class="message-container" @scroll.passive="onScroll">
        <div
          v-for="message in visible"
          :key="messageKey(message)"
          class="log-entry"
          :class="message.level.toLowerCase()">
          <div class="log-meta">
            <Tag :severity="getConsoleLevelSeverity(message.level)" :value="message.level" class="text-xs uppercase font-bold" style="min-width: 60px" />
            <span class="nh-log-time">{{ formatTimestamp(message.timestamp, timezone) }}</span>
          </div>
          <span class="log-message">{{ message.message }}</span>
        </div>
        <div v-if="!filtered.length" class="nh-log-empty">
          <UiIcon name="console" />
          <span v-if="messages.length">No messages match these filters.</span>
          <span v-else-if="!loggerSettings.enableRemoteLogger">
            Browser log streaming is off. Turn on Send hub logs to this browser in Log settings.
          </span>
          <span v-else>
            No logs yet. New hub messages at or above the {{ loggerSettings.level || 'info' }} level appear here while this tab is open.
          </span>
        </div>
      </div>
      <div class="nh-log-foot">
        <span>
          Showing latest {{ visible.length }} of {{ filtered.length }} matching
          <template v-if="filtered.length !== messages.length"> · {{ messages.length }} messages</template>
          <template v-if="!following"> · not following new messages</template>
          <template v-else> · following</template>
        </span>
        <UiButton v-if="hidden" size="sm" variant="ghost" @click="showOlder">
          Show older ({{ hidden }})
        </UiButton>
        <UiButton v-if="!following && unseen" size="sm" variant="primary" @click="jumpToLatest">
          {{ unseen }} new {{ unseen === 1 ? 'message' : 'messages' }} · Jump to latest
        </UiButton>
      </div>
    </div>
  </div>
</template>

<style scoped>
  .nh-log-toolbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    padding-bottom: 0.75rem;
  }
  .nh-log-search {
    position: relative;
    display: flex;
    align-items: center;
    flex: 1 1 14rem;
    max-width: 24rem;
  }
  .nh-log-search .nh-ic {
    position: absolute;
    left: 0.65rem;
    color: var(--nh-text-muted);
    pointer-events: none;
  }
  .nh-log-search .nh-input {
    width: 100%;
    padding-left: 2.2rem;
  }
  .nh-log-level {
    min-width: 9rem;
  }
  .message-container {
    max-height: calc(100dvh - 19rem);
    min-height: 16rem;
    overflow-y: auto;
    padding: 0.5rem;
    background: var(--nh-surface-2);
    border-radius: var(--nh-radius-m);
    border: var(--nh-border-w) solid var(--nh-border);
  }
  .log-entry {
    display: flex;
    gap: 0.75rem;
    margin-bottom: 0.25rem;
    align-items: flex-start;
    padding: 0.3rem 0.5rem;
    border-radius: var(--nh-radius-s);
  }
  .log-entry:hover {
    background: var(--nh-surface);
  }
  .log-meta {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    min-width: 180px;
    flex-shrink: 0;
  }
  .nh-log-time {
    color: var(--nh-text-muted);
    font-family: var(--nh-font-mono);
    font-size: 0.72rem;
  }
  .log-message {
    color: var(--nh-text);
    font-family: var(--nh-font-mono);
    font-size: 0.825rem;
    overflow-wrap: anywhere;
    white-space: pre-wrap;
    flex-grow: 1;
    line-height: 1.45;
  }
  .log-entry.debug .log-message { color: #c792ea; }
  .log-entry.trace .log-message { color: #9d8cff; }
  .log-entry.warn .log-message,
  .log-entry.warning .log-message { color: var(--nh-warn); }
  .log-entry.error .log-message,
  .log-entry.fatal .log-message,
  .log-entry.critical .log-message { color: var(--nh-danger); }
  .nh-log-empty {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 0.4rem;
    padding: 2rem 1rem;
    color: var(--nh-text-muted);
    font-size: 0.85rem;
    text-align: center;
  }
  .nh-log-empty .nh-ic {
    width: 1.6rem;
    height: 1.6rem;
  }
  .nh-log-foot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    margin: 0.5rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  .nh-log-foot > span {
    margin-right: auto;
  }
  @media (max-width: 768px) {
    .log-entry {
      flex-direction: column;
      gap: 0.15rem;
      padding: 0.5rem;
      margin-bottom: 0.5rem;
      border: var(--nh-border-w) solid var(--nh-border);
    }
    .log-meta {
      min-width: 0;
      width: 100%;
      justify-content: space-between;
    }
  }
</style>
