<script setup lang="ts">
  // Discovery is a dialog boundary; step navigation lives here and catalog rendering stays presentational.
  import { computed, ref, watch } from 'vue';
  import type { RouteLocationRaw } from 'vue-router';
  import type { ConnectionCatalog } from '@/types/integrations';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import IntegrationCatalog from '../catalog/IntegrationCatalog.vue';
  import { integrationTypeTitle } from '@/domain/integrations/catalog';

  const props = defineProps<{
    open: boolean;
    catalog: ConnectionCatalog | null;
    busy: boolean;
    providerRoute: (key: string) => RouteLocationRaw;
  }>();
  const emit = defineEmits<{
    close: [];
    add: [key: string];
    reload: [];
  }>();
  const selectedType = ref('');
  const title = computed(() =>
    selectedType.value ? `${integrationTypeTitle(selectedType.value, props.catalog)} · choose a provider` : 'Add integration'
  );
  watch(
    () => props.open,
    (open) => {
      if (!open) selectedType.value = '';
    }
  );
  watch(
    () => props.catalog,
    (catalog) => {
      if (selectedType.value && !catalog?.types.some((type) => type.id === selectedType.value)) selectedType.value = '';
    }
  );
</script>

<template>
  <UiDialog
    :open="open"
    :title="title"
    wide
    :dismissible="!busy"
    :back-label="selectedType ? 'Back to integration types' : undefined"
    @back="selectedType = ''"
    @close="emit('close')">
    <IntegrationCatalog
      :catalog="catalog"
      :selected-type="selectedType"
      :busy="busy"
      :provider-route="providerRoute"
      @select="selectedType = $event"
      @back="selectedType = ''"
      @add="emit('add', $event)" />
    <template #footer>
      <UiButton :disabled="busy || !catalog?.available" icon="refresh" @click="emit('reload')"
        >Reload providers</UiButton
      >
    </template>
  </UiDialog>
</template>
