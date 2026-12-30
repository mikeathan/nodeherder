<script setup lang="ts">
  import { computed, nextTick, ref, watch } from 'vue';
  import { useRoute, useRouter } from 'vue-router';
  import draggable from 'vuedraggable';
  import type { HomeBlock } from '@/types/home';
  import { RouteName } from '@/types/router';
  import { store } from '@/store';
  import { useHomeLayout } from '@/composables/home/useHomeLayout';
  import { useHomeEditor } from '@/composables/home/useHomeEditor';
  import { useHomeLayoutFiles } from '@/composables/home/useHomeLayoutFiles';
  import { useHomeGrid } from '@/composables/home/useHomeGrid';
  import { useDeviceGroups } from '@/composables/useDeviceGroups';
  import { useHub } from '@/composables/useHub';
  import { useNow } from '@/composables/useClock';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import { summarizeNetwork } from '@/domain/network';
  import { zonedFormatter } from '@/utils/display-time';
  import { overviewIssues } from '@/domain/overview';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiPageHeader from '@/components/ui/UiPageHeader.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiEmpty from '@/components/ui/UiEmpty.vue';
  import type { IconName } from '@/components/ui/icons';
  import { homeCardTitle } from '@/domain/home/cards';
  import AreaNameDialog from './AreaNameDialog.vue';
  import AddTilesDialog from './AddTilesDialog.vue';
  import MoveCardDialog from './MoveCardDialog.vue';
  import HomeAttention from './HomeAttention.vue';
  import DevicesLens from './DevicesLens.vue';
  import PowerLens from './PowerLens.vue';
  import QuietSections from './QuietSections.vue';
  import QuietEditSection from './QuietEditSection.vue';
  import QuietFocusPanel from './QuietFocusPanel.vue';
  import DeviceGroupsDialog from '@/components/groups/DeviceGroupsDialog.vue';

  type HomeLens = 'rooms' | 'devices' | 'attention' | 'power';

  const LENSES: readonly { id: HomeLens; label: string; icon: IconName }[] = [
    { id: 'rooms', label: 'Rooms', icon: 'home' },
    { id: 'devices', label: 'All devices', icon: 'devices' },
    { id: 'attention', label: 'Needs a look', icon: 'warn' },
    { id: 'power', label: 'Power', icon: 'power' },
  ];

  const route = useRoute();
  const router = useRouter();
  const editing = ref(false);
  const home = useHomeLayout({ pauseRefresh: editing });
  const deviceGroups = useDeviceGroups();
  const editor = useHomeEditor(home, editing, deviceGroups);
  const files = useHomeLayoutFiles(home);
  const groupsOpen = ref(false);
  const { layout, sources, busy, loading, writable, error, sourceError } = home;
  const editorBusy = computed(() => busy.value || deviceGroups.busy.value);
  const { areaDialogOpen, areaError, areaToRename, addDialog, addDestination, cardToMove } = editor;
  const { initialized, devices, isDeviceDisabled } = useHub();
  const now = useNow();
  const { timezone } = useHubTimezone();
  const issues = computed(() =>
    overviewIssues(devices.value, (device) => isDeviceDisabled(device.id), now.value)
  );
  const summary = computed(() => summarizeNetwork(devices.value, (device) => isDeviceDisabled(device.id), now.value));
  const lastSynced = computed(() => store.getters['hub/lastSyncedAt']() as number | null);
  const snapshot = computed(() =>
    lastSynced.value === null
      ? 'waiting for the first sync'
      : `snapshot ${zonedFormatter(timezone.value, { hour: '2-digit', minute: '2-digit' }).format(new Date(lastSynced.value))}`
  );

  /** Reads the Home view from the URL; unknown values fall back to Rooms. */
  const lens = computed<HomeLens>(() => {
    const value = route.query.lens;
    return value === 'devices' || value === 'attention' || value === 'power' ? value : 'rooms';
  });
  const fileInput = ref<HTMLInputElement | null>(null);
  const dragging = ref(false);
  // Only this interaction copy is mutable by the drag library. Accepted membership stays in Vuex.
  const blocks = ref<HomeBlock[]>([]);
  // Keep the interaction copy stable while a drag or save is in progress; the result syncs after.
  watch([layout, busy], () => {
    if (!dragging.value && !busy.value) synchronizeBlockOrder();
  }, { immediate: true });
  const gridChanges = computed(() => [blocks.value, editing.value, dragging.value]);
  const gridRoot = useHomeGrid(gridChanges);
  const tileCount = computed(() => blocks.value.reduce((total, block) => total + block.cards.length, 0));
  const areaCount = computed(() => blocks.value.filter((block) => block.kind === 'group').length);

  /** Read-only sections in accepted block order; a standalone placement stays in place as its own
   * single-card section named after the card, instead of being moved into an appended virtual group. */
  const quietBlocks = computed<HomeBlock[]>(() =>
    blocks.value.map((block) =>
      block.kind === 'group'
        ? block
        : {
            id: block.id,
            kind: 'group',
            name: homeCardTitle(block.cards[0], sources.value) || 'Home',
            cards: block.cards,
          }
    )
  );
  const focusId = computed(() => (typeof route.query.focus === 'string' ? route.query.focus : ''));
  /** Focus is a read-only panel for one group; entering edit mode returns to the all-rooms view. */
  const focusBlock = computed<HomeBlock | null>(() =>
    lens.value === 'rooms' && !editing.value ? quietBlocks.value.find((block) => block.id === focusId.value) ?? null : null
  );

  async function focusGroup(id: string) {
    if (!quietBlocks.value.some((block) => block.id === id)) return;
    await router.replace({ query: { ...route.query, focus: id } });
  }
  async function closeFocus() {
    const query = { ...route.query };
    delete query.focus;
    await router.replace({ query });
  }
  async function editFocusedGroup(block: HomeBlock) {
    const query = { ...route.query };
    delete query.focus;
    await router.replace({ query });
    editing.value = true;
    await nextTick();
    document.getElementById(`area-${block.id}`)?.scrollIntoView({ block: 'start' });
  }
  const feedback = computed(() => error.value ?? files.error.value);
  const subtitle = computed(() => {
    if (lens.value === 'devices') return `${devices.value.length} devices`;
    if (lens.value === 'power') return 'Live electricity and recorded consumption';
    if (lens.value === 'attention') {
      return issues.value.length ? `${issues.value.length} open · ranked by consequence` : `Everything looks fine · ${snapshot.value}`;
    }
    return `${areaCount.value} areas · ${tileCount.value} tiles`;
  });
  const panelLink = computed(() => ({ name: RouteName.Panel, query: { returnTo: route.fullPath } }));

  /** Leaves edit mode and closes any layout dialog before changing views. */
  function closeEditorSurfaces() {
    editing.value = false;
    editor.closeArea();
    editor.closeAddCards();
    editor.closeMoveCard();
  }

  /** Switches the Home view in the URL so reloads and back/forward keep the same reading. */
  async function setLens(next: HomeLens) {
    if (next !== 'rooms') closeEditorSurfaces();
    const query = { ...route.query };
    if (next === 'rooms') delete query.lens;
    else query.lens = next;
    if (next !== 'rooms') delete query.focus;
    if (next !== 'devices') {
      delete query.layout;
      delete query.status;
      delete query.q;
      delete query.protocol;
      delete query.power;
      delete query.group;
    }
    if (query.lens !== route.query.lens) await router.replace({ query });
    if (next === 'attention') {
      await nextTick();
      document.getElementById('nh-attention-title')?.focus();
    }
  }

  watch(lens, (value) => {
    if (value !== 'rooms') closeEditorSurfaces();
  });

  function synchronizeBlockOrder() {
    blocks.value = [...layout.value.blocks];
  }
  function beginDragging() {
    dragging.value = true;
  }
  function stopDragging() {
    dragging.value = false;
  }

  async function saveBlockOrder() {
    stopDragging();
    await editor.reorderBlocks(blocks.value.map((block) => block.id));
    synchronizeBlockOrder();
  }

  function chooseImportFile() {
    fileInput.value?.click();
  }
  function importSelectedFile(event: Event) {
    const input = event.target as HTMLInputElement;
    const file = input.files?.[0];
    input.value = '';
    if (file) void files.importFile(file);
  }

  function addStandaloneCards() {
    editor.openAddCards(null);
  }
</script>

<template>
  <div class="nh-home" :class="{ 'is-editing': editing && lens === 'rooms' }">
    <QuietFocusPanel
      v-if="focusBlock"
      :block="focusBlock"
      :blocks="quietBlocks"
      :sources="sources"
      :source-error="sourceError"
      @close="closeFocus"
      @switch="focusGroup"
      @edit="editFocusedGroup" />

    <template v-if="!focusBlock">
    <UiPageHeader title="Home" :subtitle="subtitle">
      <template #actions>
        <UiButton v-if="!editing" icon="panel" :to="panelLink">Panel mode</UiButton>
        <template v-if="lens === 'rooms'">
          <template v-if="editing">
            <UiButton icon="add" :disabled="editorBusy" @click="editor.createArea">New area</UiButton>
            <UiButton icon="export" :disabled="busy" @click="files.exportLayout">Export</UiButton>
            <UiButton icon="import" :disabled="busy || files.importing.value" @click="chooseImportFile">Import</UiButton>
            <UiButton variant="primary" icon="check" :disabled="busy" @click="editor.finish">Done</UiButton>
          </template>
          <UiButton v-else icon="edit" :disabled="!writable || loading" @click="editor.begin">Edit layout</UiButton>
        </template>
        <input
          ref="fileInput"
          type="file"
          accept=".json,application/json"
          class="sr-only"
          tabindex="-1"
          aria-hidden="true"
          @change="importSelectedFile" />
      </template>
    </UiPageHeader>

    <div class="nh-lenses" role="tablist" aria-label="Home views">
      <button
        v-for="item in LENSES"
        :id="`home-lens-${item.id}`"
        :key="item.id"
        type="button"
        role="tab"
        class="nh-lens"
        :aria-selected="lens === item.id"
        :aria-controls="`home-${item.id}-panel`"
        @click="setLens(item.id)">
        <UiIcon :name="item.icon" />
        <span>{{ item.label }}</span>
        <span v-if="item.id === 'attention' && issues.length" class="nh-lens-count">{{ issues.length }}</span>
      </button>
    </div>

    <div v-if="lens === 'rooms'" id="home-rooms-panel" role="tabpanel" aria-labelledby="home-lens-rooms">
      <div v-if="feedback" class="nh-alert is-danger" role="alert">
        {{ feedback }}
        <UiButton size="sm" :disabled="busy || loading" @click="home.load">Reload layout</UiButton>
      </div>
      <p v-if="sourceError" class="nh-alert is-warning" role="status">
        Integration results could not be updated. Device areas remain available.
      </p>
      <p v-if="editing" class="nh-alert is-info nh-home-hint" role="status">
        Drag an area by its handle, or use the arrows, to change the order. Drag a card or use Move card to place it in
        another area or directly on Home. Changes save as you go.
      </p>
      <p v-if="busy" class="sr-only" role="status">Saving Home layout</p>
      <p v-else-if="files.importing.value" class="sr-only" role="status">Importing Home layout</p>
      <div v-if="!initialized && loading && !blocks.length" aria-busy="true">Loading Home…</div>
      <UiEmpty
        v-else-if="!blocks.length"
        icon="home"
        title="No areas yet"
        text="Create an area or add individual cards to Home.">
        <UiButton :disabled="!writable || busy" @click="editor.createArea">Create your first area</UiButton>
      </UiEmpty>
      <QuietSections
        v-if="!editing && blocks.length"
        :blocks="quietBlocks"
        :sources="sources"
        :source-error="sourceError"
        @focus="focusGroup" />
      <div v-else ref="gridRoot">
        <draggable
          v-model="blocks"
          item-key="id"
          class="nh-areas"
          handle=".nh-area-handle"
          :disabled="!editing || busy"
          :animation="160"
          ghost-class="is-ghost"
          @choose="beginDragging"
          @unchoose="stopDragging"
          @end="saveBlockOrder">
          <template #item="{ element, index }">
            <div
              class="nh-home-block"
              :class="{ 'is-area': element.kind === 'group', 'is-overview': element.kind === 'card' && element.cards[0]?.kind === 'presence_overview', 'is-integration': element.kind === 'card' && !['device', 'presence', 'presence_overview'].includes(element.cards[0]?.kind ?? '') }"
              :data-home-block="element.id">
              <div class="nh-home-block-content">
                <QuietEditSection
                  :block="element"
                  :sources="sources"
                  :source-error="sourceError"
                  :editing="editing"
                  :busy="busy"
                  :index="index"
                  :count="blocks.length"
                  @move="editor.moveBlock(index, $event)"
                  @rename="editor.renameArea(element)"
                  @remove-area="editor.removeArea(element)"
                  @add-tiles="editor.openAddCards(element.id)"
                  @remove-card="editor.removeCard"
                  @move-card="editor.openMoveCard"
                  @transfer-card="editor.transferCard($event, element.id)"
                  @reorder-cards="editor.reorderCards(element.id, $event)"
                  @delete-block="editor.removeStandaloneCard(element.cards[0], $event)" />
              </div>
            </div>
          </template>
        </draggable>
      </div>
      <UiButton v-if="editing" class="nh-home-add-card" icon="add" :disabled="busy" @click="addStandaloneCards">
        Add cards to Home
      </UiButton>
    </div>

    <DevicesLens
      v-else-if="lens === 'devices'"
      id="home-devices-panel"
      role="tabpanel"
      aria-labelledby="home-lens-devices"
      @manage-groups="groupsOpen = true" />
    <PowerLens
      v-else-if="lens === 'power'"
      id="home-power-panel"
      role="tabpanel"
      aria-labelledby="home-lens-power" />
    <HomeAttention
      v-else
      id="home-attention-panel"
      role="tabpanel"
      aria-labelledby="home-lens-attention"
      :issues="issues"
      :summary="summary" />
    </template>

    <AreaNameDialog
      :open="areaDialogOpen"
      :current="areaToRename?.name"
      :busy="editorBusy"
      :server-error="areaError"
      :validate="editor.validateAreaName"
      @close="editor.closeArea"
      @save="editor.saveAreaName" />
    <AddTilesDialog
      :open="!!addDialog"
      :area-name="addDestination?.name ?? 'Home'"
      :allow-overview="!addDestination || addDestination.kind === 'card'"
      :existing="addDestination?.cards ?? []"
      :sources="sources"
      :source-error="sourceError"
      :busy="busy"
      @close="editor.closeAddCards"
      @add="editor.addCards" />
    <MoveCardDialog
      :card="cardToMove"
      :blocks="layout.blocks"
      :busy="busy"
      @close="editor.closeMoveCard"
      @save="editor.saveCardMove" />
    <DeviceGroupsDialog :open="groupsOpen" @close="groupsOpen = false" />
  </div>
</template>

<style scoped>
  .nh-lenses {
    display: flex;
    align-items: center;
    gap: 0.15rem;
    margin: 0 0 var(--nh-space);
    border-bottom: var(--nh-border-w) solid var(--nh-border);
    overflow-x: auto;
  }
  .nh-lens {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    min-height: 2.4rem;
    padding: 0 0.8rem;
    border: 0;
    border-bottom: 2px solid transparent;
    background: none;
    color: var(--nh-text-muted);
    font: inherit;
    font-size: 0.82rem;
    font-weight: 600;
    white-space: nowrap;
    cursor: pointer;
  }
  .nh-lens:hover {
    color: var(--nh-text);
  }
  .nh-lens[aria-selected='true'] {
    color: var(--nh-accent);
    border-bottom-color: var(--nh-accent);
  }
  .nh-lens .nh-ic {
    width: 1rem;
    height: 1rem;
  }
  .nh-lens-count {
    min-width: 1.05rem;
    height: 1.05rem;
    padding: 0 0.25rem;
    border-radius: 99px;
    background: var(--nh-warn);
    color: #241600;
    font-size: 0.65rem;
    line-height: 1.05rem;
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
  /* Disabled controls suppress Chromium mouseup; let Home drags finish over them. */
  .nh-home.is-editing :deep(button:disabled) {
    pointer-events: none;
  }
  .nh-home {
    container-type: inline-size;
    --nh-home-heading-height: 2rem;
    --nh-home-heading-gap: 0.6rem;
  }
  .nh-areas {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 11rem), 1fr));
    grid-auto-rows: 2px;
    gap: 0 var(--nh-gap);
    align-items: start;
  }
  .nh-home-block {
    min-width: 0;
    align-self: start;
    grid-row: auto / span 6;
  }
  .nh-home-block.is-overview {
    grid-column: span 2;
  }
  @media (max-width: 640px) {
    .nh-home-block.is-overview { grid-column: 1 / -1; }
  }
  .nh-home-block-content {
    padding-bottom: var(--nh-gap);
  }
  .nh-home :deep(.nh-home-edit-surface) {
    min-width: 0;
    border-radius: var(--nh-radius-l);
    transition: outline-color var(--nh-motion), background var(--nh-motion);
  }
  .nh-home :deep(.nh-home-edit-surface.is-editing) {
    outline: 2px dashed var(--nh-border-strong);
    outline-offset: 0.1rem;
    background: color-mix(in srgb, var(--nh-surface) 40%, transparent);
  }
  .nh-home-block.is-area,
  .nh-home-block.is-integration {
    grid-column: span 2;
  }
  .nh-home-hint {
    margin-bottom: calc(var(--nh-space) * 1.2);
  }
  .nh-home-add-card {
    margin-top: 1.5rem;
  }
  .nh-areas :deep(.nh-home-block.is-ghost) {
    opacity: 0.55;
    outline: 2px dashed var(--nh-accent);
    outline-offset: -2px;
    border-radius: var(--nh-radius-l);
  }
  .nh-alert {
    margin-bottom: 1rem;
  }
  @container (max-width: 340px) {
    .nh-areas {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
  }
</style>
