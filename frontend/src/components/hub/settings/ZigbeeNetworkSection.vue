<script setup lang="ts">
  /* Zigbee network section (spec 144/158): permit join control and mesh map diagnostic. */
  import PermitJoinCard from '@/components/zigbee/PermitJoinCard.vue';
  import ZigbeeMeshMap from '@/components/zigbee/ZigbeeMeshMap.vue';
</script>

<template>
  <section class="nh-section" aria-labelledby="zigbee-network-heading">
    <header class="nh-section-head">
      <h2 id="zigbee-network-heading">Zigbee network</h2>
      <p class="nh-help">
        On-demand topology from Zigbee2MQTT. Maps are kept in memory until the hub restarts.
      </p>
    </header>
    <PermitJoinCard />
    <ZigbeeMeshMap />
  </section>
</template>
