<script setup lang="ts">
  /* Device filter controls shared by the All devices lens (domain/network.ts filterDevices). */
  import { computed } from 'vue';
  import { Device } from '@/types/device';
  import type { DeviceGroupEntry } from '@/types/groups';
  import { DeviceFilters } from '@/domain/network';
  import { resolveProtocol } from '@/domain/devices';
  import { PRESENTATION_LABEL } from '@/domain/devices/presentation';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';

  const props = withDefaults(
    defineProps<{ modelValue: DeviceFilters; devices: Device[]; groups?: readonly DeviceGroupEntry[] }>(),
    { groups: () => [] }
  );
  const emit = defineEmits<{
    (e: 'update:modelValue', value: DeviceFilters): void;
    (e: 'manage-groups'): void;
  }>();

  const set = <K extends keyof DeviceFilters>(key: K, value: DeviceFilters[K]) => emit('update:modelValue', { ...props.modelValue, [key]: value });

  const protocols = computed(() => {
    const ids = [...new Set(props.devices.map((d) => d.connection_type).filter(Boolean))].sort();
    return [{ value: 'all', label: 'All protocols' }, ...ids.map((id) => ({ value: id, label: resolveProtocol(id).label }))];
  });
  const statuses = [
    { value: 'all', label: 'Any status' },
    { value: 'online', label: PRESENTATION_LABEL.online },
    { value: 'attention', label: 'Needs a look' },
    { value: 'not-reporting', label: PRESENTATION_LABEL['not-reporting'] },
    { value: 'starting', label: PRESENTATION_LABEL.starting },
    { value: 'unknown', label: PRESENTATION_LABEL.unknown },
    { value: 'quiet', label: 'Quiet (online)' },
    { value: 'stale', label: 'Stale' },
    { value: 'offline', label: PRESENTATION_LABEL.offline },
    { value: 'disabled', label: PRESENTATION_LABEL.disabled },
  ];
  const powers = [
    { value: 'all', label: 'Any power' },
    { value: 'battery', label: 'Battery' },
    { value: 'mains', label: 'Mains' },
  ];
  const groupOptions = computed(() => [
    { value: 'all', label: 'All device groups' },
    { value: 'ungrouped', label: 'Ungrouped' },
    ...props.groups.map((group) => ({ value: group.id, label: group.name })),
  ]);
</script>

<template>
  <div class="nh-filterbar" role="group" aria-label="Device filters">
    <UiSelect :model-value="modelValue.status" :options="statuses" label="Status" @update:model-value="set('status', $event as DeviceFilters['status'])" />
    <UiSelect :model-value="modelValue.group" :options="groupOptions" label="Device group" @update:model-value="set('group', $event as string)" />
    <UiSelect v-if="protocols.length > 2" :model-value="modelValue.protocol" :options="protocols" label="Protocol" @update:model-value="set('protocol', $event as string)" />
    <UiSelect :model-value="modelValue.power" :options="powers" label="Power source" @update:model-value="set('power', $event as DeviceFilters['power'])" />
    <UiButton size="sm" variant="ghost" icon="groups" @click="emit('manage-groups')">Manage device groups</UiButton>
  </div>
</template>

<style scoped>
  .nh-filterbar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    margin-bottom: var(--nh-space);
  }
  @media (max-width: 640px) {
    .nh-filterbar > .nh-select {
      flex: 1 1 8rem;
    }
  }
</style>
