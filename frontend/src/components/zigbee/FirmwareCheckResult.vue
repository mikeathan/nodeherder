<script setup lang="ts">
  /*
   * Read-only presentation of the last OTA check outcome or transient checking
   * state (spec 156). Release notes stay plain text; only http(s) sources become
   * links, and no server fetch or HTML rendering is involved.
   */
  import { computed } from 'vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';
  import { firmwareCheckErrorText, safeFirmwareSourceUrl } from '@/domain/zigbee/firmware';
  import type { FirmwareSummary } from '@/types/device';

  const props = defineProps<{ firmware?: FirmwareSummary }>();
  const check = computed(() => props.firmware?.check);
  const sourceUrl = computed(() => safeFirmwareSourceUrl(check.value?.source));
</script>

<template>
  <div v-if="check" class="nh-fw-check">
    <p v-if="check.status === 'checking'" class="nh-fw-check-line" role="status">
      <span class="nh-spin" aria-hidden="true" />
      <span>Checking for updates…</span>
    </p>
    <template v-else>
      <p v-if="check.status === 'failed'" class="nh-fw-check-line is-failed">
        <UiIcon name="warn" />
        <span>Last check failed: {{ firmwareCheckErrorText(check.error) }}</span>
      </p>
      <p v-else-if="check.updateAvailable !== undefined" class="nh-fw-check-line">
        <UiIcon :name="check.updateAvailable ? 'info' : 'check'" />
        <span>{{ check.updateAvailable ? 'Last check found an update' : 'Last check found no update' }}</span>
        <span v-if="check.downgrade" class="nh-fw-downgrade">(downgrade)</span>
      </p>
      <p v-if="check.checkedAt" class="nh-fw-muted">
        Checked <RelativeTime :value="check.checkedAt" />
      </p>
      <p v-if="check.releaseNotes" class="nh-fw-notes">{{ check.releaseNotes }}</p>
      <p v-if="check.source" class="nh-fw-source">
        <span>Source: </span>
        <a v-if="sourceUrl" :href="sourceUrl" target="_blank" rel="noopener noreferrer nofollow">{{ check.source }}</a>
        <code v-else>{{ check.source }}</code>
      </p>
    </template>
  </div>
</template>

<style scoped>
  .nh-fw-check {
    display: grid;
    gap: 0.2rem;
    font-size: 0.9rem;
  }
  .nh-fw-check-line {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.35rem;
    margin: 0;
  }
  .nh-fw-check-line.is-failed {
    color: var(--nh-danger-strong);
  }
  .nh-fw-muted {
    margin: 0;
    color: var(--nh-text-muted);
  }
  .nh-fw-downgrade {
    color: var(--nh-warn-strong);
  }
  .nh-fw-notes {
    margin: 0.3rem 0 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .nh-fw-source {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .nh-fw-source a {
    color: var(--nh-accent-strong);
  }
  .nh-fw-source code {
    font-family: var(--nh-font-mono);
  }
</style>
