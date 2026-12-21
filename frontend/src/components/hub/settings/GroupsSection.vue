<script setup lang="ts">
  /* Hub groups section (spec 144): canonical entry for the shared device group manager. */
  import { ref } from 'vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import DeviceGroupsDialog from '@/components/groups/DeviceGroupsDialog.vue';

  const open = ref(false);
</script>

<template>
  <section class="nh-section" aria-labelledby="groups-heading">
    <header class="nh-section-head">
      <h2 id="groups-heading">Groups</h2>
      <p class="nh-help">
        Group devices to filter All devices and bind Home areas. Assign one group per device; changes here also update
        Home headings and bindings.
      </p>
    </header>
    <div>
      <UiButton icon="groups" @click="open = true">Manage groups</UiButton>
    </div>
    <DeviceGroupsDialog :open="open" @close="open = false" />
  </section>
</template>
