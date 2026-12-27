<script setup lang="ts">
  import { RouteName } from '@/types/router';
  import type { ConnectionInstance } from '@/types/integrations';
  import UiButton from '@/components/ui/UiButton.vue';

  /** Shared inventory actions for list rows and cards, including layout-edit controls. */
  defineProps<{
    item: ConnectionInstance;
    editing: boolean;
    busy: boolean;
    first: boolean;
    last: boolean;
    continuous: boolean;
    refreshText: string;
    refreshLabel: string;
  }>();
  defineEmits<{
    refresh: [];
    hide: [];
    move: [offset: number];
  }>();
</script>

<template>
  <div class="inv-actions">
    <template v-if="editing">
      <UiButton
        variant="ghost"
        icon="moveUp"
        :label="`Move ${item.name} earlier`"
        :disabled="busy || first"
        data-move="-1"
        @click="$emit('move', -1)" />
      <UiButton
        variant="ghost"
        icon="moveDown"
        :label="`Move ${item.name} later`"
        :disabled="busy || last"
        data-move="1"
        @click="$emit('move', 1)" />
      <UiButton
        variant="ghost"
        icon="hide"
        :aria-label="`Hide ${item.name} from page`"
        :disabled="busy"
        @click="$emit('hide')"
        ><span>Hide</span></UiButton
      >
    </template>
    <template v-else>
      <UiButton
        v-if="!continuous && item.enabled"
        size="sm"
        :icon="item.operation_id ? 'interview' : 'refresh'"
        :aria-label="refreshLabel"
        :disabled="busy"
        @click="$emit('refresh')"
        >{{ refreshText }}</UiButton
      >
      <UiButton
        variant="ghost"
        icon="settings"
        :to="{ name: RouteName.Integration, params: { id: item.id } }"
        :label="`Open ${item.name} settings`" />
    </template>
  </div>
</template>

<style scoped>
  .inv-actions {
    position: relative;
    z-index: 1;
    display: flex;
    align-items: center;
    justify-content: flex-end;
    flex-wrap: wrap;
    gap: 0.35rem;
    min-width: 0;
  }
  .inv-actions .nh-btn {
    min-height: 2.25rem;
    padding: 0 0.6rem;
    font-size: 0.72rem;
  }
  .inv-actions .nh-btn.is-icon {
    width: 2.25rem;
    padding: 0;
  }
  .inv-actions .nh-btn .nh-ic {
    width: 0.9rem;
    height: 0.9rem;
  }
  @container integrations-page (max-width: 900px) {
    .inv-actions .nh-btn {
      min-height: 2.75rem;
      padding: 0 0.7rem;
      font-size: 0.78rem;
    }
    .inv-actions .nh-btn.is-icon {
      width: 2.75rem;
      padding: 0;
    }
    .inv-actions .nh-btn .nh-ic {
      width: 1.05rem;
      height: 1.05rem;
    }
  }
</style>
