<script setup lang="ts">
  import { computed, nextTick, ref, watch } from 'vue';
  import UiPageHeader from '@/components/ui/UiPageHeader.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiSegmented from '@/components/ui/UiSegmented.vue';
  import type { IconName } from '@/components/ui/icons';
  import ConnectionFeedback from '../shared/ConnectionFeedback.vue';
  import ConnectionBoard from './ConnectionBoard.vue';
  import ConnectionCatalogDialog from './ConnectionCatalogDialog.vue';
  import { useConnectionsBoard } from '@/composables/integrations/useConnectionsBoard';
  import { useIntegrationView } from '@/composables/integrations/useIntegrationView';
  import type { IntegrationView } from '@/domain/integrations/integration-view';
  import {
    integrationTypeIcon,
    integrationTypeRank,
    integrationTypeTitle,
  } from '@/domain/integrations/catalog';
  import {
    connectionAttentionSummary,
    connectionEntryStatus,
    connectionMatchesQuery,
    connectionProviderName,
    type ConnectionEntryStatus,
  } from '@/domain/integrations/connection-board';
  import '../connections.css';

  const VIEW_OPTIONS: readonly { value: IntegrationView; label: string; icon: IconName }[] = [
    { value: 'list', label: 'List', icon: 'list' },
    { value: 'card', label: 'Card', icon: 'cards' },
  ];

  const {
    state,
    byId,
    busy,
    error,
    load,
    refresh,
    remember,
    catalog,
    layout,
    reloadLayout,
  } = useConnectionsBoard();
  const { editing, visible, hidden } = layout;
  const { open } = catalog;
  const { view, setView } = useIntegrationView();

  const root = ref<HTMLElement | null>(null);
  const search = ref('');
  const typeFilter = ref('');
  const statusFilter = ref<ConnectionEntryStatus | 'all'>('all');
  const hiddenOpen = ref(false);

  const visibleInstances = computed(() =>
    visible.value.flatMap((entry) => byId.value.get(entry.instance_id) ?? [])
  );
  const hiddenInstances = computed(() => hidden.value.flatMap((entry) => byId.value.get(entry.instance_id) ?? []));
  const typeOptions = computed(() => {
    const counts = new Map<string, { count: number; attention: number }>();
    for (const item of visibleInstances.value) {
      const typeId = item.provider_key.split('/')[0];
      if (!typeId) continue;
      const current = counts.get(typeId) ?? { count: 0, attention: 0 };
      current.count += 1;
      if (connectionEntryStatus(item) === 'attention') current.attention += 1;
      counts.set(typeId, current);
    }
    return Array.from(counts, ([id, value]) => ({
      id,
      title: integrationTypeTitle(id, state.value.catalog),
      icon: integrationTypeIcon(id),
      count: value.count,
      attention: value.attention,
    })).sort(
      (left, right) =>
        integrationTypeRank(left.id) - integrationTypeRank(right.id) || left.title.localeCompare(right.title)
    );
  });
  const statusCounts = computed(() => {
    const counts = { all: visibleInstances.value.length, ready: 0, attention: 0, disabled: 0 };
    for (const item of visibleInstances.value) {
      const status = connectionEntryStatus(item);
      if (status === 'attention') counts.attention += 1;
      else if (status === 'disabled') counts.disabled += 1;
      else counts.ready += 1;
    }
    return counts;
  });
  const summary = computed(() => {
    const { all, ready, attention, disabled } = statusCounts.value;
    return `${all} integration${all === 1 ? '' : 's'} · ${ready} ready · ${attention} ${
      attention === 1 ? 'needs' : 'need'
    } attention · ${disabled} disabled`;
  });
  const attentionItems = computed(() =>
    visibleInstances.value.filter((item) => connectionEntryStatus(item) === 'attention')
  );
  const attentionDetail = computed(() => connectionAttentionSummary(visibleInstances.value));
  const filteredEntries = computed(() =>
    visible.value.filter((entry) => {
      const item = byId.value.get(entry.instance_id);
      if (!item) return false;
      const typeId = item.provider_key.split('/')[0];
      return (
        (!typeFilter.value || typeId === typeFilter.value) &&
        (statusFilter.value === 'all' || connectionEntryStatus(item) === statusFilter.value) &&
        connectionMatchesQuery(item, search.value, state.value.catalog)
      );
    })
  );
  const filteredCount = computed(() => filteredEntries.value.length);
  const hasFilters = computed(
    () => !!search.value.trim() || !!typeFilter.value || statusFilter.value !== 'all'
  );
  const hiddenOnly = computed(() => !visibleInstances.value.length && hiddenInstances.value.length > 0);

  watch(typeOptions, (options) => {
    if (typeFilter.value && !options.some((option) => option.id === typeFilter.value)) typeFilter.value = '';
  });
  watch(
    () => hiddenInstances.value.length,
    (count) => {
      if (!count) hiddenOpen.value = false;
    }
  );

  function clearFilters() {
    search.value = '';
    typeFilter.value = '';
    statusFilter.value = 'all';
  }
  function reviewAttention() {
    statusFilter.value = 'attention';
  }
  function attentionLabel(count: number): string {
    return `${count} ${count === 1 ? 'needs' : 'need'} attention`;
  }
  function changeView(next: IntegrationView) {
    setView(next);
  }
  async function focusAction(action: string) {
    await nextTick();
    root.value?.querySelector<HTMLElement>(`[data-board-${action}]`)?.focus();
  }
  async function saveLayout() {
    if (await layout.save()) {
      hiddenOpen.value = false;
      await focusAction('edit');
    }
  }
  function hide(id: string) {
    layout.hide(id);
    void focusAction('save');
  }
  function cancelLayout() {
    layout.cancel();
    hiddenOpen.value = false;
    void focusAction('edit');
  }
  async function focusAfterHiddenChange() {
    await nextTick();
    const firstVisible = (elements: NodeListOf<HTMLElement> | undefined) =>
      Array.from(elements ?? []).find((element) => element.offsetParent !== null);
    const nextShow = root.value?.querySelector<HTMLElement>('.hidden-row .nh-btn');
    if (nextShow) {
      nextShow.focus();
      return;
    }
    const toggle = firstVisible(root.value?.querySelectorAll<HTMLElement>('[data-board-hidden]'));
    const search = firstVisible(root.value?.querySelectorAll<HTMLElement>('.search-box input'));
    (toggle ?? search ?? root.value)?.focus();
  }
  async function restore(id: string) {
    if (editing.value) {
      layout.show(id);
      await focusAfterHiddenChange();
      return;
    }
    if (!(await layout.restore(id))) return;
    await focusAfterHiddenChange();
  }
</script>

<template>
  <div ref="root" class="connections connections-board-page" :aria-busy="busy">
    <UiPageHeader title="Integrations" :subtitle="visibleInstances.length ? summary : undefined">
      <template #actions>
        <template v-if="editing">
          <UiButton class="page-edit-action" :disabled="busy" @click="cancelLayout">Cancel</UiButton>
          <UiButton
            class="page-add-action"
            variant="primary"
            icon="check"
            :disabled="busy"
            data-board-save
            @click="saveLayout"
            >Save layout</UiButton
          >
        </template>
        <template v-else>
          <UiButton
            v-if="state.instances.length"
            class="page-edit-action"
            icon="edit"
            :disabled="busy || (state.instances.length > 0 && !state.board)"
            data-board-edit
            @click="layout.begin"
            >Edit layout</UiButton
          >
          <UiButton
            class="page-add-action"
            variant="primary"
            icon="add"
            :disabled="busy || !state.catalog?.available"
            data-board-add
            @click="open = true"
            >Add integration</UiButton
          >
        </template>
      </template>
    </UiPageHeader>
    <ConnectionFeedback :error="error" :busy="busy" compact-busy />
    <p v-if="busy && !state.catalog" class="connection-muted">Loading integrations…</p>
    <UiButton v-if="error" :disabled="busy" @click="reloadLayout">Reload integrations</UiButton>
    <div v-if="state.catalog?.availability_error" class="connection-notice" role="status">
      <p>{{ state.catalog.availability_error.message }}</p>
      <UiButton :disabled="busy" @click="load">Check again</UiButton>
    </div>

    <section v-if="attentionItems.length" class="attention-banner" aria-label="Integrations needing attention">
      <span class="banner-icon"><UiIcon name="warn" /></span>
      <div class="banner-copy">
        <strong
          >{{ attentionItems.length }} integration{{ attentionItems.length === 1 ? '' : 's' }}
          {{ attentionItems.length === 1 ? 'needs' : 'need' }} attention</strong
        >
        <span class="banner-details">{{ attentionDetail }}</span>
      </div>
      <UiButton size="sm" @click="reviewAttention">Review</UiButton>
    </section>
    <div v-if="editing" class="edit-note" role="status">
      <UiIcon name="edit" />
      <span
        >Editing layout — reorder entries within their type, or hide an entry from this page. Hidden integrations
        stay configured.</span
      >
    </div>

    <div class="split-layout" :class="{ 'is-empty': !visibleInstances.length }">
      <nav v-if="visibleInstances.length" class="type-rail" aria-label="Integration types">
        <button
          type="button"
          class="rail-item"
          :aria-label="`All integrations (${visibleInstances.length})`"
          :aria-pressed="!typeFilter"
          @click="typeFilter = ''"
        >
          <span class="rail-icon"><UiIcon name="connections" /></span>
          <span class="rail-label">All integrations</span>
          <span class="count">{{ visibleInstances.length }}</span>
        </button>
        <button
          v-for="option in typeOptions"
          :key="option.id"
          type="button"
          class="rail-item"
          :aria-label="`${option.title} (${option.count})${option.attention ? `, ${attentionLabel(option.attention)}` : ''}`"
          :aria-pressed="typeFilter === option.id"
          @click="typeFilter = option.id"
        >
          <span class="rail-icon"><UiIcon :name="option.icon" /></span>
          <span class="rail-label">{{ option.title }}</span>
          <span v-if="option.attention" class="rail-alert" aria-hidden="true">
            <UiIcon name="warn" />
            <span>{{ option.attention }}</span>
          </span>
          <span class="count">{{ option.count }}</span>
        </button>
        <template v-if="hiddenInstances.length">
          <div class="rail-divider" aria-hidden="true"></div>
          <button
            type="button"
            class="rail-item rail-hidden"
            data-board-hidden
            :aria-expanded="hiddenOpen"
            :aria-label="`Hidden integrations (${hiddenInstances.length})`"
            @click="hiddenOpen = !hiddenOpen"
          >
            <span class="rail-icon"><UiIcon name="hide" /></span>
            <span class="rail-label">Hidden</span>
            <span class="count">{{ hiddenInstances.length }}</span>
          </button>
        </template>
      </nav>

      <div class="inventory-pane" :class="{ 'has-type-filter': !!typeFilter }">
        <div v-if="visibleInstances.length" class="toolbar c-desktop-toolbar">
          <div class="toolbar-row">
            <label class="search-box">
              <span class="sr-only">Search integrations</span>
              <UiIcon name="search" />
              <input
                v-model="search"
                type="search"
                placeholder="Search name, provider, postcode or result"
                autocomplete="off" />
            </label>
            <div class="status-chips" role="group" aria-label="Filter by status">
              <button
                type="button"
                class="chip"
                :aria-pressed="statusFilter === 'all'"
                @click="statusFilter = 'all'">
                All <span class="count">{{ statusCounts.all }}</span>
              </button>
              <button
                type="button"
                class="chip attention-chip"
                :aria-pressed="statusFilter === 'attention'"
                @click="statusFilter = 'attention'">
                Needs attention <span class="count">{{ statusCounts.attention }}</span>
              </button>
              <button
                type="button"
                class="chip"
                :aria-pressed="statusFilter === 'ready'"
                @click="statusFilter = 'ready'">
                Ready <span class="count">{{ statusCounts.ready }}</span>
              </button>
              <button
                type="button"
                class="chip"
                :aria-pressed="statusFilter === 'disabled'"
                @click="statusFilter = 'disabled'">
                Disabled <span class="count">{{ statusCounts.disabled }}</span>
              </button>
            </div>
          </div>
          <div class="toolbar-meta">
            <span aria-live="polite">{{
              hasFilters
                ? `Showing ${filteredCount} of ${visibleInstances.length} integrations`
                : `${visibleInstances.length} configured integrations`
            }}</span>
            <div class="meta-actions">
              <button v-if="hasFilters && filteredCount" type="button" class="link-btn" @click="clearFilters">
                Clear filters
              </button>
              <UiSegmented
                class="view-toggle"
                :model-value="view"
                :options="VIEW_OPTIONS"
                label="Integration view"
                @update:model-value="changeView" />
            </div>
          </div>
        </div>

        <div v-if="visibleInstances.length" class="c-mobile-toolbar">
          <label class="search-box">
            <span class="sr-only">Search integrations</span>
            <UiIcon name="search" />
            <input
              v-model="search"
              type="search"
              placeholder="Search name, provider, postcode or result"
              autocomplete="off" />
          </label>
          <div class="c-mobile-filters">
            <label class="c-mobile-select">
              <span class="sr-only">Filter by type</span>
              <select v-model="typeFilter" aria-label="Filter by type">
                <option value="">All types</option>
                <option v-for="option in typeOptions" :key="option.id" :value="option.id">
                  {{ option.title }} ({{ option.count }})
                </option>
              </select>
            </label>
            <label class="c-mobile-select">
              <span class="sr-only">Filter by status</span>
              <select v-model="statusFilter" aria-label="Filter by status">
                <option value="all">All statuses ({{ statusCounts.all }})</option>
                <option value="attention">Needs attention ({{ statusCounts.attention }})</option>
                <option value="ready">Ready ({{ statusCounts.ready }})</option>
                <option value="disabled">Disabled ({{ statusCounts.disabled }})</option>
              </select>
            </label>
            <button
              v-if="hiddenInstances.length"
              type="button"
              class="c-mobile-hidden"
              data-board-hidden
              :aria-expanded="hiddenOpen"
              :aria-label="`Hidden integrations (${hiddenInstances.length})`"
              @click="hiddenOpen = !hiddenOpen">
              <UiIcon name="hide" />
              <span class="count-badge" aria-hidden="true">{{ hiddenInstances.length }}</span>
            </button>
          </div>
          <div class="toolbar-meta">
            <span aria-live="polite">{{
              hasFilters
                ? `Showing ${filteredCount} of ${visibleInstances.length} integrations`
                : `${visibleInstances.length} configured integrations`
            }}</span>
            <div class="meta-actions">
              <button v-if="hasFilters && filteredCount" type="button" class="link-btn" @click="clearFilters">
                Clear filters
              </button>
              <UiSegmented
                class="view-toggle"
                :model-value="view"
                :options="VIEW_OPTIONS"
                label="Integration view"
                @update:model-value="changeView" />
            </div>
          </div>
        </div>

        <section v-if="hiddenOpen && hiddenInstances.length" class="hidden-panel" aria-label="Hidden integrations">
          <h2>Hidden integrations ({{ hiddenInstances.length }})</h2>
          <div v-for="item in hiddenInstances" :key="item.id" class="hidden-row">
            <div class="copy">
              <strong>{{ item.name }}</strong>
              <span
                >{{ connectionProviderName(item, state.catalog)
                }}<template v-if="item.postcode"> · {{ item.postcode }}</template> · configured, hidden from this
                page</span
              >
            </div>
            <UiButton :disabled="busy" :aria-label="`Show ${item.name} on page`" @click="restore(item.id)"
              >Show on page</UiButton
            >
          </div>
        </section>

        <ConnectionBoard
          v-if="visibleInstances.length && filteredEntries.length"
          :entries="filteredEntries"
          :instances="byId"
          :catalog="state.catalog"
          :editing="editing"
          :busy="busy"
          :show-type-label="!typeFilter"
          :view="view"
          @open="remember"
          @refresh="refresh"
          @move="layout.move"
          @hide="hide" />

        <div v-else-if="visibleInstances.length" class="empty-state" role="status">
          <div class="empty-icon"><UiIcon name="search" /></div>
          <h2>No integrations match these filters</h2>
          <p>Try a different search, status or type. Your configured integrations are still available.</p>
          <div class="empty-actions">
            <UiButton @click="clearFilters">Clear filters</UiButton>
          </div>
        </div>

        <div v-else-if="state.catalog?.available && !busy" class="empty-state" role="status">
          <div class="empty-icon"><UiIcon :name="hiddenOnly ? 'hide' : 'connections'" /></div>
          <h2>{{ hiddenOnly ? 'No integrations on this page' : 'No integrations yet' }}</h2>
          <p>
            {{
              hiddenOnly
                ? 'Hidden integrations stay configured but are not shown on this page. Show them again or add another integration.'
                : 'Add an integration to see its latest information on this page.'
            }}
          </p>
          <div v-if="hiddenOnly" class="empty-actions">
            <UiButton @click="hiddenOpen = !hiddenOpen">{{
              hiddenOpen ? 'Hide hidden list' : `Show hidden (${hiddenInstances.length})`
            }}</UiButton>
          </div>
        </div>
      </div>
    </div>

    <ConnectionCatalogDialog
      :open="open"
      :catalog="state.catalog"
      :busy="busy"
      :provider-route="catalog.providerRoute"
      @close="open = false"
      @add="catalog.add"
      @reload="catalog.reloadProviders" />
  </div>
</template>

<style scoped>
  .connections-board-page {
    container-type: inline-size;
    container-name: integrations-page;
    min-width: 0;
  }
  .connection-board-page > .nh-btn {
    margin-bottom: 1rem;
  }
  .attention-banner {
    display: flex;
    align-items: flex-start;
    gap: 0.65rem;
    padding: 0.75rem 0.85rem;
    margin-bottom: 1rem;
    border: 1px solid color-mix(in srgb, var(--nh-warn) 36%, transparent);
    border-radius: var(--nh-radius-m);
    background: color-mix(in srgb, var(--nh-warn) 9%, var(--nh-surface));
  }
  .attention-banner .banner-icon {
    color: var(--nh-warn-strong);
    padding-top: 0.05rem;
  }
  .attention-banner .banner-icon .nh-ic {
    width: 1rem;
    height: 1rem;
  }
  .attention-banner .banner-copy {
    flex: 1;
    min-width: 0;
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
  .attention-banner .banner-copy strong {
    display: block;
    color: var(--nh-text);
    font-size: 0.84rem;
    font-weight: 650;
    margin-bottom: 0.1rem;
  }
  .attention-banner .nh-btn {
    flex: none;
  }
  .edit-note {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.6rem 0.75rem;
    margin-bottom: 0.8rem;
    border: 1px solid color-mix(in srgb, var(--nh-accent) 40%, transparent);
    border-radius: var(--nh-radius-m);
    background: var(--nh-accent-soft);
    font-size: 0.8rem;
  }
  .edit-note .nh-ic {
    color: var(--nh-accent);
    width: 0.95rem;
    height: 0.95rem;
  }
  .split-layout {
    display: grid;
    grid-template-columns: 13.125rem minmax(0, 1fr);
    gap: 1.25rem;
    align-items: start;
    min-width: 0;
  }
  .split-layout.is-empty {
    grid-template-columns: minmax(0, 1fr);
  }
  .type-rail {
    position: sticky;
    top: 0.6rem;
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    padding: 0.5rem;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    min-width: 0;
  }
  .rail-item {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    width: 100%;
    min-height: 2.35rem;
    padding: 0.4rem 0.55rem;
    border: 0;
    border-radius: var(--nh-radius-s);
    background: transparent;
    color: var(--nh-text-muted);
    font: inherit;
    font-size: 0.8rem;
    font-weight: 600;
    text-align: start;
    cursor: pointer;
  }
  .rail-item:hover {
    background: var(--nh-surface-2);
    color: var(--nh-text);
  }
  .rail-item[aria-pressed='true'] {
    background: var(--nh-accent-soft);
    color: var(--nh-text);
  }
  .rail-icon {
    display: grid;
    place-items: center;
    flex: none;
    width: 1.55rem;
    height: 1.55rem;
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface-2);
  }
  .rail-item[aria-pressed='true'] .rail-icon {
    background: color-mix(in srgb, var(--nh-accent) 14%, transparent);
  }
  .rail-item .rail-icon .nh-ic {
    width: 0.95rem;
    height: 0.95rem;
  }
  .rail-item[aria-pressed='true'] .rail-icon .nh-ic {
    color: var(--nh-accent);
  }
  .rail-label {
    min-width: 0;
    flex: 1;
    overflow-wrap: anywhere;
  }
  .rail-item .count {
    font-size: 0.68rem;
    font-weight: 700;
    color: var(--nh-text-muted);
    background: var(--nh-surface-2);
    border-radius: 999px;
    padding: 0.1rem 0.4rem;
  }
  .rail-item .rail-alert {
    display: inline-flex;
    align-items: center;
    gap: 0.1rem;
    color: var(--nh-warn-strong);
    font-size: 0.65rem;
    font-weight: 700;
    white-space: nowrap;
  }
  .rail-item .rail-alert .nh-ic {
    width: 0.7rem;
    height: 0.7rem;
    color: currentColor;
  }
  .rail-divider {
    height: 1px;
    background: var(--nh-border);
    margin: 0.35rem 0.15rem;
  }
  .rail-hidden {
    background: transparent;
  }
  .inventory-pane {
    min-width: 0;
  }
  .toolbar {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: 0.55rem;
    margin-bottom: 0.65rem;
  }
  .toolbar-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    min-width: 0;
  }
  .search-box {
    flex: 1 1 15rem;
    display: flex;
    align-items: center;
    gap: 0.5rem;
    min-height: 2.5rem;
    padding: 0 0.7rem;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    color: var(--nh-text-muted);
  }
  .search-box:focus-within {
    outline: 2px solid var(--nh-focus);
    outline-offset: 1px;
  }
  .search-box .nh-ic {
    width: 1rem;
    height: 1rem;
  }
  .connections-board-page .search-box input {
    flex: 1;
    min-width: 0;
    min-height: 0;
    width: auto;
    box-sizing: border-box;
    border: 0;
    border-radius: 0;
    outline: 0;
    background: transparent;
    color: var(--nh-text);
    font: inherit;
    font-size: 0.8rem;
    padding: 0.45rem 0;
  }
  .connections-board-page .search-box input::placeholder {
    color: var(--nh-text-muted);
    opacity: 0.85;
  }
  .status-chips {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    min-width: 0;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    min-height: 2.25rem;
    padding: 0 0.65rem;
    border: 1px solid var(--nh-border);
    border-radius: 999px;
    background: var(--nh-surface);
    color: var(--nh-text-muted);
    font: inherit;
    font-size: 0.72rem;
    font-weight: 600;
    cursor: pointer;
    white-space: nowrap;
  }
  .chip:hover {
    color: var(--nh-text);
    border-color: var(--nh-border-strong);
  }
  .chip[aria-pressed='true'] {
    color: var(--nh-text);
    border-color: color-mix(in srgb, var(--nh-accent) 55%, transparent);
    background: var(--nh-accent-soft);
  }
  .chip .count {
    display: grid;
    place-items: center;
    min-width: 1.1rem;
    height: 1.1rem;
    padding: 0 0.25rem;
    border-radius: 999px;
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    font-size: 0.62rem;
    font-weight: 700;
  }
  .chip[aria-pressed='true'] .count {
    color: var(--nh-text);
  }
  .attention-chip[aria-pressed='true'] {
    border-color: color-mix(in srgb, var(--nh-warn) 45%, transparent);
    background: color-mix(in srgb, var(--nh-warn) 12%, var(--nh-surface));
  }
  .toolbar-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  .link-btn {
    border: 0;
    background: transparent;
    color: var(--nh-accent-strong);
    font: inherit;
    font-weight: 600;
    font-size: 0.72rem;
    cursor: pointer;
    padding: 0.2rem 0.1rem;
  }
  .link-btn:hover {
    text-decoration: underline;
  }
  .meta-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
  }
  .c-mobile-toolbar {
    display: none;
  }
  .c-mobile-filters {
    display: grid;
    grid-template-columns: minmax(0, 1fr) minmax(0, 1fr) 2.75rem;
    gap: 0.45rem;
    align-items: center;
  }
  .c-mobile-select {
    display: block;
    min-width: 0;
  }
  .c-mobile-select select {
    width: 100%;
    min-height: 2.75rem;
    padding: 0 1.5rem 0 0.6rem;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    color: var(--nh-text);
    font: inherit;
    font-size: 0.78rem;
    font-weight: 600;
  }
  .c-mobile-hidden {
    position: relative;
    display: grid;
    place-items: center;
    width: 2.75rem;
    height: 2.75rem;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    color: var(--nh-text-muted);
    cursor: pointer;
  }
  .c-mobile-hidden .nh-ic {
    width: 1.05rem;
    height: 1.05rem;
  }
  .c-mobile-hidden .count-badge {
    position: absolute;
    top: -0.25rem;
    right: -0.25rem;
    display: grid;
    place-items: center;
    min-width: 1rem;
    height: 1rem;
    padding: 0 0.25rem;
    border-radius: 999px;
    border: 2px solid var(--nh-bg);
    background: var(--nh-surface-2);
    color: var(--nh-text);
    font-size: 0.55rem;
    font-weight: 800;
  }
  .hidden-panel {
    display: grid;
    gap: 0.5rem;
    padding: 0.7rem 0.75rem;
    margin-bottom: 0.8rem;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
  }
  .hidden-panel h2 {
    margin: 0;
    font-size: 0.68rem;
    text-transform: uppercase;
    letter-spacing: 0.08em;
    color: var(--nh-text-muted);
  }
  .hidden-row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    padding-top: 0.5rem;
    border-top: 1px solid var(--nh-border);
    font-size: 0.78rem;
  }
  .hidden-row:first-of-type {
    padding-top: 0;
    border-top: 0;
  }
  .hidden-row .copy {
    flex: 1;
    min-width: 10rem;
  }
  .hidden-row .copy span {
    display: block;
    margin-top: 0.05rem;
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  .empty-state {
    border: 1px dashed var(--nh-border-strong);
    border-radius: var(--nh-radius-m);
    background: color-mix(in srgb, var(--nh-surface) 55%, transparent);
    padding: 1.9rem 1rem;
    text-align: center;
    color: var(--nh-text-muted);
  }
  .empty-icon {
    width: 2.35rem;
    height: 2.35rem;
    margin: 0 auto 0.65rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
    display: grid;
    place-items: center;
  }
  .empty-icon .nh-ic {
    width: 1.15rem;
    height: 1.15rem;
  }
  .empty-state h2 {
    color: var(--nh-text);
    font-size: 0.95rem;
    margin-bottom: 0.25rem;
  }
  .empty-state p {
    font-size: 0.8rem;
    max-width: 48ch;
    margin: 0 auto 0.85rem;
  }
  .empty-actions {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 0.5rem;
  }

  @container integrations-page (max-width: 900px) {
    .page-edit-action {
      flex: 0 0 auto;
      background: transparent;
      border-color: transparent;
      color: var(--nh-text-muted);
      padding: 0 0.5rem;
    }
    .page-add-action {
      flex: 1 1 auto;
    }
    .attention-banner {
      flex-wrap: nowrap;
      align-items: center;
      padding: 0.65rem 0.75rem;
      gap: 0.5rem;
    }
    .attention-banner .banner-copy strong {
      margin-bottom: 0;
    }
    .attention-banner .banner-details {
      display: none;
    }
    .split-layout {
      display: block;
    }
    .type-rail {
      display: none;
    }
    .c-desktop-toolbar {
      display: none;
    }
    .c-mobile-toolbar {
      display: grid;
      gap: 0.5rem;
      margin-bottom: 0.75rem;
    }
    .search-box {
      flex-basis: 100%;
      min-height: 2.75rem;
    }
    .c-mobile-toolbar .search-box input {
      font-size: 0.85rem;
    }
    .c-mobile-toolbar .link-btn {
      min-height: 2.75rem;
      padding: 0 0.25rem;
    }
    .view-toggle :deep(button) {
      min-height: 2.75rem;
      padding: 0 0.7rem;
    }
  }
</style>
