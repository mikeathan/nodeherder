<script setup lang="ts">
  /* ESPHome devices section (spec 144): add and manage connections outside the device inventory. */
  import ESPHomeDeviceActions from '@/components/device-list/esphome/ESPHomeDeviceActions.vue';
</script>

<template>
  <section class="nh-section" aria-labelledby="esphome-heading">
    <header class="nh-section-head">
      <h2 id="esphome-heading">ESPHome devices</h2>
      <p class="nh-help">
        Connect ESPHome devices on your local network. Added devices appear automatically in All devices; Zigbee devices
        continue to use Permit join.
      </p>
    </header>
    <div class="nh-esphome-actions">
      <ESPHomeDeviceActions />
    </div>
  </section>
</template>

<style scoped>
  .nh-esphome-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
</style>
