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
      <h2 id="groups-heading">Device groups</h2>
      <p class="nh-help">
        Group devices to filter All devices. Home sections are separate; changes here don’t rename or re-icon them.
      </p>
    </header>
    <p class="nh-muted nh-section-note">Looking for Home sections? Use <b>Home → Edit layout</b>.</p>
    <div>
      <UiButton icon="groups" @click="open = true">Manage device groups</UiButton>
    </div>
    <DeviceGroupsDialog :open="open" @close="open = false" />
  </section>
</template>

<style scoped>
  .nh-section-note {
    margin: 0 0 0.75rem;
    font-size: 0.82rem;
  }
</style>
