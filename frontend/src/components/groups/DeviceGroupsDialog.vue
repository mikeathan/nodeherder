<script setup lang="ts">
  /*
   * Canonical device-group manager (spec 140): one master-detail dialog for manual names,
   * ordering and one-group-per-device allocation. Accepted state lives in Vuex; failed saves
   * keep the last accepted layout and surface a reload action.
   */
  import { computed, ref, watch } from 'vue';
  import type { Device } from '@/types/device';
  import { useHub } from '@/composables/useHub';
  import { useDeviceGroups } from '@/composables/useDeviceGroups';
  import { confirm } from '@/composables/useConfirm';
  import {
    GROUPS_LIMITS,
    addGroup,
    assignDevice,
    deleteGroup,
    groupNameError,
    moveGroup,
    newGroupId,
    renameGroup,
    setGroupIcon,
    GROUP_ICON_OPTIONS,
    DEFAULT_GROUP_ICON,
    groupIconName,
    type GroupIconName,
  } from '@/domain/groups';
  import { sortDevices } from '@/domain/network';
  import { deviceIcon, groupIconPath } from '@/components/ui/icons';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';

  type GroupView = 'all' | 'ungrouped' | string;

  const props = defineProps<{ open: boolean }>();
  const emit = defineEmits<{ (e: 'close'): void }>();

  const { devices } = useHub();
  const { layout, groups, assignments, busy, loading, error, load, save } = useDeviceGroups();

  const selected = ref<GroupView>('all');
  const search = ref('');
  const creating = ref(false);
  const newName = ref('');
  const newError = ref<string | null>(null);
  const renaming = ref(false);
  const renameName = ref('');
  const renameError = ref<string | null>(null);
  const editingIcon = ref(false);
  const statusMessage = ref('');

  const orderedDevices = computed(() => sortDevices(devices.value, 'name'));
  const counts = computed(() => {
    const result = new Map<string, number>();
    const knownGroups = new Set(groups.value.map((group) => group.id));
    for (const device of devices.value) {
      const groupId = assignments.value[device.id];
      if (groupId && knownGroups.has(groupId)) result.set(groupId, (result.get(groupId) ?? 0) + 1);
    }
    return result;
  });
  const ungroupedCount = computed(() => {
    const knownGroups = new Set(groups.value.map((group) => group.id));
    return devices.value.filter((device) => {
      const groupId = assignments.value[device.id];
      return !groupId || !knownGroups.has(groupId);
    }).length;
  });
  const selectedGroup = computed(() =>
    selected.value === 'all' || selected.value === 'ungrouped'
      ? undefined
      : groups.value.find((group) => group.id === selected.value)
  );
  const selectedIndex = computed(() => groups.value.findIndex((group) => group.id === selected.value));
  const groupOptions = computed(() => [
    { value: '', label: 'Ungrouped' },
    ...groups.value.map((group) => ({ value: group.id, label: group.name })),
  ]);
  const viewTitle = computed(() => {
    if (selected.value === 'ungrouped') return 'Ungrouped';
    if (selected.value === 'all') return 'All devices';
    return selectedGroup.value?.name ?? 'Device group';
  });
  const visibleDevices = computed(() => {
    const q = search.value.trim().toLowerCase();
    const knownGroups = new Set(groups.value.map((group) => group.id));
    return orderedDevices.value.filter((device) => {
      const groupId = assignments.value[device.id];
      const assigned = groupId && knownGroups.has(groupId) ? groupId : '';
      if (selected.value === 'ungrouped' && assigned) return false;
      if (selected.value !== 'all' && selected.value !== 'ungrouped' && assigned !== selected.value) return false;
      if (q && !`${device.friendly_name} ${device.id} ${device.description ?? ''}`.toLowerCase().includes(q)) return false;
      return true;
    });
  });

  function assignedGroup(deviceId: string): string {
    const groupId = assignments.value[deviceId] ?? '';
    return groups.value.some((group) => group.id === groupId) ? groupId : '';
  }

  function resetTransient() {
    search.value = '';
    creating.value = false;
    newName.value = '';
    newError.value = null;
    renaming.value = false;
    renameName.value = '';
    renameError.value = null;
    editingIcon.value = false;
    statusMessage.value = '';
  }

  function selectView(view: GroupView) {
    selected.value = view;
    renaming.value = false;
    renameError.value = null;
    editingIcon.value = false;
    statusMessage.value = '';
  }

  function beginCreate() {
    creating.value = true;
    newName.value = '';
    newError.value = null;
    renaming.value = false;
    editingIcon.value = false;
  }

  async function submitCreate() {
    if (!layout.value) return;
    if (groups.value.length >= GROUPS_LIMITS.groups) {
      newError.value = `You can create up to ${GROUPS_LIMITS.groups} device groups.`;
      return;
    }
    const validation = groupNameError(layout.value, newName.value);
    if (validation) {
      newError.value = validation;
      return;
    }
    const id = newGroupId();
    const proposal = addGroup(layout.value, newName.value, id);
    if (await save(proposal)) {
      creating.value = false;
      newError.value = null;
      selected.value = id;
      statusMessage.value = `Created ${newName.value.trim()}`;
    }
  }

  function beginRename() {
    if (!selectedGroup.value) return;
    renameName.value = selectedGroup.value.name;
    renameError.value = null;
    renaming.value = true;
    editingIcon.value = false;
    statusMessage.value = '';
  }

  async function chooseGroupIcon(icon: GroupIconName) {
    if (!layout.value || !selectedGroup.value || busy.value) return;
    const currentToken = selectedGroup.value.icon ?? '';
    const nextToken = icon === DEFAULT_GROUP_ICON ? '' : icon;
    if (currentToken === nextToken) return;
    if (await save(setGroupIcon(layout.value, selectedGroup.value.id, icon))) {
      statusMessage.value = `Icon updated for ${selectedGroup.value.name}`;
    }
  }

  async function submitRename() {
    if (!layout.value || !selectedGroup.value) return;
    const validation = groupNameError(layout.value, renameName.value, selectedGroup.value.id);
    if (validation) {
      renameError.value = validation;
      return;
    }
    const proposal = renameGroup(layout.value, selectedGroup.value.id, renameName.value);
    if (await save(proposal)) {
      renaming.value = false;
      renameError.value = null;
      statusMessage.value = `Renamed to ${renameName.value.trim()}`;
    }
  }

  async function moveSelected(delta: number) {
    if (!layout.value || !selectedGroup.value) return;
    const index = selectedIndex.value;
    const target = index + delta;
    if (target < 0 || target >= groups.value.length) return;
    if (await save(moveGroup(layout.value, index, target))) {
      statusMessage.value = `Moved ${selectedGroup.value.name} ${delta < 0 ? 'earlier' : 'later'}`;
    }
  }

  async function removeSelected() {
    if (!layout.value || !selectedGroup.value) return;
    const group = selectedGroup.value;
    const count = counts.value.get(group.id) ?? 0;
    const accepted = await confirm({
      title: `Delete ${group.name}?`,
      message: `${count} device${count === 1 ? '' : 's'} ${count === 1 ? 'returns' : 'return'} to Ungrouped. Home sections and their cards are kept.`,
      confirmLabel: 'Delete device group',
      danger: true,
    });
    if (!accepted) return;
    if (await save(deleteGroup(layout.value, group.id))) {
      selected.value = 'ungrouped';
      renaming.value = false;
      statusMessage.value = `Deleted ${group.name}`;
    }
  }

  async function assign(device: Device, value: unknown) {
    if (!layout.value || busy.value) return;
    const target = typeof value === 'string' ? value : '';
    if (assignedGroup(device.id) === target) return;
    const proposal = assignDevice(layout.value, device.id, target);
    if (await save(proposal)) {
      const destination = target ? groups.value.find((group) => group.id === target)?.name ?? 'group' : 'Ungrouped';
      statusMessage.value = `${device.friendly_name} moved to ${destination}`;
    }
  }

  watch(
    () => props.open,
    (open) => {
      if (!open) return;
      resetTransient();
      selected.value = groups.value[0]?.id ?? 'all';
      if (!layout.value) void load();
    }
  );

  watch(groups, (list) => {
    if (selected.value === 'all' || selected.value === 'ungrouped') return;
    if (!list.some((group) => group.id === selected.value)) selected.value = 'all';
  });
</script>

<template>
  <UiDialog
    :open="open"
    title="Device groups"
    wide
    fullscreen-mobile
    drag-dismiss
    :dismissible="!busy"
    @close="emit('close')">
    <div class="nh-groups">
      <aside class="nh-groups-rail" aria-label="Device groups">
        <div class="nh-groups-rail-head">
          <h3>Device groups</h3>
          <UiButton size="sm" icon="add" :disabled="busy || groups.length >= GROUPS_LIMITS.groups" @click="beginCreate">New group</UiButton>
        </div>
        <form v-if="creating" class="nh-groups-create" @submit.prevent="submitCreate">
          <label class="sr-only" for="new-group-name">New device group name</label>
          <input
            id="new-group-name"
            v-model="newName"
            class="nh-input"
            autocomplete="off"
            maxlength="60"
            placeholder="Device group name"
            :disabled="busy"
            autofocus
            :aria-invalid="!!newError || undefined" />
          <p v-if="newError" class="nh-groups-error" role="alert">{{ newError }}</p>
          <div class="nh-groups-form-actions">
            <UiButton size="sm" :disabled="busy" @click="creating = false">Cancel</UiButton>
            <UiButton size="sm" variant="primary" type="submit" :disabled="busy">Create</UiButton>
          </div>
        </form>
        <nav class="nh-groups-list" aria-label="Device group views">
          <button
            type="button"
            class="nh-groups-row"
            :aria-current="selected === 'all' ? 'true' : undefined"
            @click="selectView('all')">
            <UiIcon name="devices" />
            <span class="nh-groups-row-name">All devices</span>
            <span class="nh-groups-row-count">{{ devices.length }}</span>
          </button>
          <button
            v-for="group in groups"
            :key="group.id"
            type="button"
            class="nh-groups-row"
            :aria-current="selected === group.id ? 'true' : undefined"
            @click="selectView(group.id)">
            <UiIcon :path="groupIconPath(group.icon)" />
            <span class="nh-groups-row-name">{{ group.name }}</span>
            <span class="nh-groups-row-count">{{ counts.get(group.id) ?? 0 }}</span>
          </button>
          <button
            type="button"
            class="nh-groups-row"
            :aria-current="selected === 'ungrouped' ? 'true' : undefined"
            @click="selectView('ungrouped')">
            <UiIcon name="unknown" />
            <span class="nh-groups-row-name">Ungrouped</span>
            <span class="nh-groups-row-count">{{ ungroupedCount }}</span>
          </button>
        </nav>
        <p class="nh-groups-help">Assign one group per device. Device groups filter All devices; Home sections are separate.</p>
      </aside>

      <section class="nh-groups-detail" aria-label="Device group devices">
        <header class="nh-groups-detail-head">
          <template v-if="selectedGroup && renaming">
            <form class="nh-groups-rename" @submit.prevent="submitRename">
              <label class="sr-only" for="rename-group-name">Device group name</label>
              <input
                id="rename-group-name"
                v-model="renameName"
                class="nh-input"
                autocomplete="off"
                maxlength="60"
                :disabled="busy"
                autofocus
                :aria-invalid="!!renameError || undefined" />
              <div class="nh-groups-form-actions">
                <UiButton size="sm" :disabled="busy" @click="renaming = false">Cancel</UiButton>
                <UiButton size="sm" variant="primary" type="submit" :disabled="busy">Save</UiButton>
              </div>
              <p v-if="renameError" class="nh-groups-error" role="alert">{{ renameError }}</p>
            </form>
          </template>
          <template v-else>
            <div class="nh-groups-title">
              <div class="nh-groups-title-line">
                <span v-if="selectedGroup" class="nh-groups-title-icon" aria-hidden="true">
                  <UiIcon :path="groupIconPath(selectedGroup.icon)" />
                </span>
                <h3>{{ viewTitle }}</h3>
              </div>
              <p v-if="selectedGroup">
                {{ counts.get(selectedGroup.id) ?? 0 }} device{{ (counts.get(selectedGroup.id) ?? 0) === 1 ? '' : 's' }}
              </p>
              <p v-else-if="selected === 'ungrouped'">{{ ungroupedCount }} device{{ ungroupedCount === 1 ? '' : 's' }}</p>
              <p v-else>{{ devices.length }} device{{ devices.length === 1 ? '' : 's' }}</p>
            </div>
            <div v-if="selectedGroup" class="nh-groups-actions">
              <UiButton size="sm" icon="edit" :disabled="busy" @click="beginRename">Rename</UiButton>
              <UiButton
                size="sm"
                icon="palette"
                :aria-expanded="editingIcon"
                :disabled="busy"
                @click="editingIcon = !editingIcon">Change icon</UiButton>
              <UiButton
                size="sm"
                icon="moveUp"
                label="Move group earlier"
                :disabled="busy || selectedIndex <= 0"
                @click="moveSelected(-1)" />
              <UiButton
                size="sm"
                icon="moveDown"
                label="Move group later"
                :disabled="busy || selectedIndex >= groups.length - 1"
                @click="moveSelected(1)" />
              <UiButton size="sm" variant="danger" icon="delete" :disabled="busy" @click="removeSelected">Delete</UiButton>
            </div>
          </template>
        </header>

        <div
          v-if="selectedGroup && editingIcon && !renaming"
          class="nh-groups-icon-picker"
          role="group"
          :aria-label="`Choose icon for ${selectedGroup.name}`">
          <button
            v-for="choice in GROUP_ICON_OPTIONS"
            :key="choice.value"
            type="button"
            class="nh-groups-icon-choice"
            :aria-pressed="groupIconName(selectedGroup.icon) === choice.value"
            :aria-label="choice.label"
            :title="choice.label"
            :disabled="busy"
            @click="chooseGroupIcon(choice.value)">
            <UiIcon :path="groupIconPath(choice.value)" />
          </button>
        </div>

        <p v-if="error" class="nh-alert is-danger nh-groups-alert" role="alert">
          {{ error }}
          <UiButton size="sm" :disabled="busy || loading" @click="load()">Reload</UiButton>
        </p>
        <p v-if="statusMessage" class="sr-only" role="status">{{ statusMessage }}</p>

        <label class="nh-groups-search">
          <UiIcon name="search" />
          <span class="sr-only">Search devices</span>
          <input v-model="search" class="nh-input" type="search" placeholder="Search devices" :disabled="busy" />
        </label>

        <p v-if="loading && !layout" class="nh-muted" role="status">Loading device groups…</p>
        <p v-else-if="!devices.length" class="nh-muted">No devices yet.</p>
        <p v-else-if="!visibleDevices.length" class="nh-muted">No devices match this view.</p>
        <ul v-else class="nh-groups-devices">
          <li v-for="device in visibleDevices" :key="device.id" class="nh-groups-device" :data-device="device.id">
            <span class="nh-groups-device-icon"><UiIcon :path="deviceIcon(device)" /></span>
            <span class="nh-groups-device-text">
              <b>{{ device.friendly_name }}</b>
              <small>{{ device.description || device.id }}</small>
            </span>
            <UiSelect
              :model-value="assignedGroup(device.id)"
              :options="groupOptions"
              :label="`Device group for ${device.friendly_name}`"
              :disabled="busy || !layout"
              @update:model-value="assign(device, $event)" />
          </li>
        </ul>
      </section>
    </div>
    <template #footer>
      <span class="nh-groups-save-status" aria-live="polite">{{ busy ? 'Saving device groups…' : 'Device groups save automatically' }}</span>
      <UiButton variant="primary" :disabled="busy" @click="emit('close')">Done</UiButton>
    </template>
  </UiDialog>
</template>

<style scoped>
  .nh-groups {
    display: grid;
    grid-template-columns: minmax(11rem, 14rem) minmax(0, 1fr);
    gap: 1rem;
    min-height: min(32rem, 62dvh);
    min-width: 0;
  }
  .nh-groups-rail {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
    min-width: 0;
    padding-right: 0.75rem;
    border-right: var(--nh-border-w) solid var(--nh-border);
  }
  .nh-groups-rail-head,
  .nh-groups-detail-head {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    flex-wrap: wrap;
  }
  .nh-groups h3 {
    margin: 0;
    font-size: 0.95rem;
  }
  .nh-groups-rail-head h3 {
    color: var(--nh-text-muted);
    font-size: 0.8rem;
    text-transform: uppercase;
    letter-spacing: 0.04em;
  }
  .nh-groups-list {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    overflow: auto;
    min-height: 0;
  }
  .nh-groups-row {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    width: 100%;
    min-height: 2.35rem;
    padding: 0.35rem 0.5rem;
    border: 0;
    border-radius: var(--nh-radius-m);
    background: transparent;
    color: var(--nh-text);
    text-align: left;
    cursor: pointer;
  }
  .nh-groups-row:hover {
    background: var(--nh-surface-2);
  }
  .nh-groups-row[aria-current='true'] {
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong, var(--nh-accent));
  }
  .nh-groups-row .nh-ic {
    flex: none;
    width: 1.05rem;
    height: 1.05rem;
    color: var(--nh-text-muted);
  }
  .nh-groups-row[aria-current='true'] .nh-ic {
    color: currentColor;
  }
  .nh-groups-row-name {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 600;
    font-size: 0.85rem;
  }
  .nh-groups-row-count {
    flex: none;
    min-width: 1.35rem;
    padding: 0.1rem 0.35rem;
    border-radius: 99px;
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    font-size: 0.72rem;
    text-align: center;
    font-variant-numeric: tabular-nums;
  }
  .nh-groups-create,
  .nh-groups-rename {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    min-width: 0;
  }
  .nh-groups-rename {
    flex: 1;
  }
  .nh-groups-form-actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.35rem;
  }
  .nh-groups-error {
    margin: 0;
    color: var(--nh-danger-strong);
    font-size: 0.78rem;
  }
  .nh-groups-help {
    margin: auto 0 0;
    color: var(--nh-text-muted);
    font-size: 0.76rem;
    line-height: 1.4;
  }
  .nh-groups-detail {
    display: flex;
    flex-direction: column;
    gap: 0.65rem;
    min-width: 0;
    min-height: 0;
  }
  .nh-groups-title p {
    margin: 0.15rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.78rem;
  }
  .nh-groups-title-line {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    min-width: 0;
  }
  .nh-groups-title-icon {
    display: inline-grid;
    place-items: center;
    width: 1.75rem;
    height: 1.75rem;
    flex: none;
    border-radius: var(--nh-radius-s);
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong);
  }
  .nh-groups-title-icon .nh-ic {
    width: 1rem;
    height: 1rem;
  }
  .nh-groups-icon-picker {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(2.4rem, 1fr));
    gap: 0.35rem;
    padding: 0.5rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
  }
  .nh-groups-icon-choice {
    display: grid;
    place-items: center;
    width: 2.4rem;
    height: 2.4rem;
    padding: 0;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    cursor: pointer;
  }
  .nh-groups-icon-choice:hover:not(:disabled) {
    color: var(--nh-text);
    border-color: var(--nh-border-strong);
  }
  .nh-groups-icon-choice[aria-pressed='true'] {
    background: var(--nh-accent-soft);
    border-color: var(--nh-accent);
    color: var(--nh-accent-strong);
  }
  .nh-groups-icon-choice:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: 1px;
  }
  .nh-groups-icon-choice .nh-ic {
    width: 1.15rem;
    height: 1.15rem;
  }
  @media (pointer: coarse) {
    .nh-groups-icon-picker { grid-template-columns: repeat(auto-fill, minmax(var(--nh-touch-h), 1fr)); }
    .nh-groups-icon-choice { width: var(--nh-touch-h); height: var(--nh-touch-h); }
  }
  .nh-groups-actions {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    flex-wrap: wrap;
  }
  .nh-groups-alert {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.5rem;
    padding: 0.5rem 0.65rem;
  }
  .nh-groups-search {
    position: relative;
    display: flex;
    align-items: center;
  }
  .nh-groups-search > .nh-ic {
    position: absolute;
    left: 0.6rem;
    color: var(--nh-text-muted);
    pointer-events: none;
  }
  .nh-groups-search .nh-input {
    width: 100%;
    padding-left: 2rem;
  }
  .nh-groups-devices {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    overflow: auto;
    min-height: 0;
  }
  .nh-groups-device {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) minmax(7.5rem, auto);
    align-items: center;
    gap: 0.6rem;
    padding: 0.45rem 0.5rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
  }
  .nh-groups-device-icon {
    display: grid;
    place-items: center;
    width: 1.9rem;
    height: 1.9rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-accent-soft);
    color: var(--nh-accent);
  }
  .nh-groups-device-text {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .nh-groups-device-text b,
  .nh-groups-device-text small {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nh-groups-device-text b {
    font-size: 0.85rem;
  }
  .nh-groups-device-text small {
    color: var(--nh-text-muted);
    font-size: 0.72rem;
  }
  .nh-groups-device :deep(.nh-select) {
    min-width: 7rem;
    max-width: 11rem;
    height: 2rem;
    font-size: 0.8rem;
  }
  .nh-groups-save-status {
    margin-right: auto;
    color: var(--nh-text-muted);
    font-size: 0.78rem;
  }
  @media (max-width: 720px) {
    .nh-groups {
      grid-template-columns: 1fr;
      min-height: 0;
    }
    .nh-groups-rail {
      padding: 0 0 0.75rem;
      border-right: 0;
      border-bottom: var(--nh-border-w) solid var(--nh-border);
    }
    .nh-groups-list {
      flex-direction: row;
      flex-wrap: wrap;
      overflow: visible;
    }
    .nh-groups-row {
      width: auto;
      flex: 0 1 auto;
    }
    .nh-groups-row-name {
      max-width: 10rem;
    }
    .nh-groups-help {
      display: none;
    }
    .nh-groups-device {
      grid-template-columns: auto minmax(0, 1fr);
    }
    .nh-groups-device :deep(.nh-select) {
      grid-column: 2;
      width: 100%;
      max-width: none;
    }
  }
</style>
