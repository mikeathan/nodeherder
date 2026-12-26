<script setup lang="ts">
  /*
   * Global search command palette (spec 136). Mounted once in the non-panel app shell;
   * one query searches loaded devices, automations, integrations, pages and settings sections,
   * with keyboard combobox/listbox behavior inside the shared dialog focus trap.
   */
  import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue';
  import { useRouter } from 'vue-router';
  import { useGlobalSearchPanel } from '@/composables/useGlobalSearchPanel';
  import { useGlobalSearch } from '@/composables/useGlobalSearch';
  import {
    GLOBAL_SEARCH_CATEGORY_LABELS,
    groupSearchResults,
    searchCandidates,
    type GlobalSearchCandidate,
  } from '@/domain/global-search';
  import { ICONS } from '@/components/ui/icons';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiEmpty from '@/components/ui/UiEmpty.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';

  const router = useRouter();
  const { open, show, hide } = useGlobalSearchPanel();
  const sources = useGlobalSearch();

  const baseId = useId();
  const listId = `${baseId}-results`;
  const inputRef = ref<HTMLInputElement | null>(null);
  const query = ref('');
  const activeIndex = ref(0);

  const results = computed(() => searchCandidates(query.value, sources.candidates.value));
  const groups = computed(() => groupSearchResults(results.value));
  const flatResults = computed(() => groups.value.flatMap((group) => group.items));
  const indexedGroups = computed(() => {
    let offset = 0;
    return groups.value.map((group) => ({
      ...group,
      items: group.items.map((item) => ({ item, index: offset++ })),
    }));
  });

  const showList = computed(() => query.value.trim() !== '' && flatResults.value.length > 0);
  const loadingSources = computed(
    () => sources.automationsLoading.value || sources.integrationState.value === 'loading'
  );
  const optionId = (index: number) => `${baseId}-option-${index}`;
  const activeDescendant = computed(() =>
    showList.value ? optionId(activeIndex.value) : undefined
  );
  const resultStatus = computed(() => {
    const trimmed = query.value.trim();
    if (!trimmed) return '';
    const count = flatResults.value.length;
    if (loadingSources.value && count === 0) return '';
    return `${count} result${count === 1 ? '' : 's'} for “${trimmed}”`;
  });
  const notices = computed(() => {
    const list: string[] = [];
    if (!sources.connected.value) list.push('Live updates paused — searching loaded data only.');
    else if (sources.automationsLoading.value) list.push('Loading automations…');
    else if (sources.automationState.value === 'error')
      list.push('Automations could not be loaded. Reopen search to try again.');
    if (sources.integrationState.value === 'loading') list.push('Loading integrations…');
    else if (sources.integrationState.value === 'error')
      list.push('Integrations could not be loaded. Reopen search to try again.');
    else if (sources.integrationsUnavailable.value) list.push('Integrations are unavailable on this hub.');
    return list;
  });

  watch(query, () => {
    activeIndex.value = 0;
  });
  watch(
    () => flatResults.value.length,
    (length) => {
      if (!length) activeIndex.value = 0;
      else if (activeIndex.value >= length) activeIndex.value = length - 1;
    }
  );
  watch(
    open,
    (isOpen) => {
      if (isOpen) {
        query.value = '';
        activeIndex.value = 0;
        sources.start();
        void nextTick(() => inputRef.value?.focus());
      } else {
        sources.stop();
        query.value = '';
        activeIndex.value = 0;
      }
    },
    { immediate: true }
  );

  function setActive(index: number) {
    if (activeIndex.value !== index) activeIndex.value = index;
  }

  function moveActive(delta: number) {
    const total = flatResults.value.length;
    if (!total) return;
    activeIndex.value = (activeIndex.value + delta + total) % total;
    void nextTick(() => {
      document.getElementById(optionId(activeIndex.value))?.scrollIntoView({ block: 'nearest' });
    });
  }

  function onInputKeydown(event: KeyboardEvent) {
    if (event.isComposing) return;
    if (event.key === 'ArrowDown') {
      if (!showList.value) return;
      event.preventDefault();
      moveActive(1);
    } else if (event.key === 'ArrowUp') {
      if (!showList.value) return;
      event.preventDefault();
      moveActive(-1);
    } else if (event.key === 'Enter' && showList.value) {
      const item = flatResults.value[activeIndex.value];
      if (!item) return;
      event.preventDefault();
      choose(item);
    }
  }

  function choose(item: GlobalSearchCandidate) {
    hide();
    void router.push(item.to);
  }

  function onShortcut(event: KeyboardEvent) {
    if (event.repeat || event.defaultPrevented || event.altKey || event.shiftKey) return;
    if (!(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== 'k') return;
    event.preventDefault();
    if (open.value) {
      inputRef.value?.focus();
      inputRef.value?.select();
    } else {
      show();
    }
  }

  onMounted(() => window.addEventListener('keydown', onShortcut));
  onBeforeUnmount(() => {
    window.removeEventListener('keydown', onShortcut);
    sources.stop();
    // The shared open ref outlives this component (panel route unmount/logout); reset it so
    // a later mount cannot reopen the palette from stale state.
    hide();
  });
</script>

<template>
  <UiDialog :open="open" title="Search" wide fullscreen-mobile @close="hide">
    <div class="nh-search-box">
      <UiIcon name="search" />
      <input
        ref="inputRef"
        v-model="query"
        class="nh-search-input"
        type="search"
        role="combobox"
        autocomplete="off"
        spellcheck="false"
        autofocus
        placeholder="Search devices, automations, integrations, pages and settings"
        aria-label="Search devices, automations, integrations, pages and settings"
        aria-autocomplete="list"
        aria-haspopup="listbox"
        :aria-expanded="showList ? 'true' : 'false'"
        :aria-controls="showList ? listId : undefined"
        :aria-activedescendant="activeDescendant"
        @keydown="onInputKeydown" />
    </div>

    <p v-if="notices.length" class="nh-search-notices" role="status" aria-live="polite">
      {{ notices.join(' · ') }}
    </p>
    <span v-if="resultStatus" class="sr-only" role="status" aria-live="polite">{{ resultStatus }}</span>

    <p v-if="!query.trim()" class="nh-search-hint">
      Search devices, automations, integrations, pages and settings. Use ↑ ↓ to move, Enter to open and Esc to close.
    </p>
    <div
      v-else-if="showList"
      :id="listId"
      class="nh-search-results"
      role="listbox"
      aria-label="Search results">
      <div
        v-for="group in indexedGroups"
        :key="group.category"
        class="nh-search-group"
        role="group"
        :aria-labelledby="`${baseId}-${group.category}`">
        <p :id="`${baseId}-${group.category}`" class="nh-search-group-label">{{ group.label }}</p>
        <div
          v-for="entry in group.items"
          :id="optionId(entry.index)"
          :key="`${entry.item.category}:${entry.item.id}`"
          class="nh-search-option"
          :class="{ 'is-active': entry.index === activeIndex }"
          role="option"
          :aria-selected="entry.index === activeIndex"
          @mousedown.prevent
          @mousemove="setActive(entry.index)"
          @click="choose(entry.item)">
          <span class="nh-search-option-icon">
            <UiIcon :path="entry.item.icon ?? ICONS.search" />
          </span>
          <span class="nh-search-option-text">
            <b>{{ entry.item.title }}</b>
            <small v-if="entry.item.description">{{ entry.item.description }}</small>
          </span>
          <span class="nh-search-option-kind">{{ GLOBAL_SEARCH_CATEGORY_LABELS[entry.item.category] }}</span>
        </div>
      </div>
    </div>
    <p v-else-if="loadingSources" class="nh-search-hint">Searching available sources…</p>
    <UiEmpty
      v-else
      icon="search"
      title="No matches"
      :text="`Nothing matches “${query.trim()}”. Try a device name, automation, integration, page or setting.`" />

    <template #footer>
      <span class="nh-search-footer-hint">
        <span class="nh-search-hint-keyboard">↑ ↓ move · Enter open · Esc close</span>
        <span class="nh-search-hint-touch">Tap a result to open</span>
      </span>
    </template>
  </UiDialog>
</template>

<style scoped>
  .nh-search-box {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    padding: 0 0.75rem;
    min-height: 2.85rem;
    border: var(--nh-border-w) solid var(--nh-border-strong);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    color: var(--nh-text-muted);
  }
  .nh-search-box:focus-within {
    outline: 2px solid var(--nh-focus);
    outline-offset: -1px;
  }
  .nh-search-input {
    flex: 1;
    min-width: 0;
    height: 2.8rem;
    border: 0;
    outline: none;
    background: transparent;
    color: var(--nh-text);
    font-size: 0.95rem;
  }
  .nh-search-input::placeholder {
    color: var(--nh-text-muted);
  }
  .nh-search-input:focus-visible {
    outline: none;
  }
  .nh-search-notices {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.78rem;
  }
  .nh-search-hint {
    margin: 0;
    padding: 0.4rem 0.15rem 0.2rem;
    color: var(--nh-text-muted);
    font-size: 0.85rem;
  }
  .nh-search-results {
    display: flex;
    flex-direction: column;
    gap: 0.65rem;
  }
  .nh-search-group {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }
  .nh-search-group-label {
    margin: 0;
    padding: 0 0.4rem 0.2rem;
    color: var(--nh-text-muted);
    font-size: 0.7rem;
    font-weight: 650;
    letter-spacing: 0.05em;
    text-transform: uppercase;
  }
  .nh-search-option {
    display: flex;
    align-items: center;
    gap: 0.65rem;
    min-height: var(--nh-ctl-h);
    padding: 0.4rem 0.55rem;
    border: var(--nh-border-w) solid transparent;
    border-radius: var(--nh-radius-m);
    cursor: pointer;
  }
  .nh-search-option.is-active {
    background: var(--nh-accent-soft);
    border-color: var(--nh-accent);
  }
  .nh-search-option-icon {
    display: grid;
    place-items: center;
    flex: none;
    width: 1.9rem;
    height: 1.9rem;
    border-radius: 0.5rem;
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
  }
  .nh-search-option.is-active .nh-search-option-icon {
    color: var(--nh-accent-strong);
  }
  .nh-search-option-text {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
  }
  .nh-search-option-text b,
  .nh-search-option-text small {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nh-search-option-text b {
    font-size: 0.88rem;
    font-weight: 600;
  }
  .nh-search-option-text small {
    color: var(--nh-text-muted);
    font-size: 0.74rem;
  }
  .nh-search-option-kind {
    flex: none;
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    font-weight: 600;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .nh-search-footer-hint {
    margin-right: auto;
    color: var(--nh-text-muted);
    font-size: 0.74rem;
  }
  .nh-search-hint-touch {
    display: none;
  }
  @media (pointer: coarse), (max-width: 719px) {
    .nh-search-box,
    .nh-search-option {
      min-height: var(--nh-touch-h);
    }
    /* 16px avoids iOS Safari focus zoom on the primary input. */
    .nh-search-input {
      font-size: 1rem;
    }
    .nh-search-option-kind {
      display: none;
    }
    .nh-search-hint-keyboard {
      display: none;
    }
    .nh-search-hint-touch {
      display: inline;
    }
  }
</style>
