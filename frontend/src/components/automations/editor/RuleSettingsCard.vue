<script setup lang="ts">
  /*
   * Rule settings for one automation: on/off, optional daily enable/disable times and
   * description. Keeps the existing payload fields (enabled, schedules, description) and
   * explains the hub's schedule behavior in plain language.
   */
  import { computed } from 'vue';
  import { Automation, TimeScheduleType } from '@/types/automation.type';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiToggle from '@/components/ui/UiToggle.vue';
  import UiButton from '@/components/ui/UiButton.vue';

  const automation = defineModel<Automation>({ required: true });

  const schedules = computed(() => automation.value.schedules ?? []);
  const scheduled = computed(() => schedules.value.length > 0);
  const hasType = (type: TimeScheduleType) => schedules.value.some((s) => s.type === type);

  const stateExplanation = computed(() => {
    if (scheduled.value) return 'Daily times below can turn it on or off.';
    if (automation.value.enabled) return 'Runs whenever its trigger conditions are met.';
    return 'It will not run until you turn it on.';
  });

  function add(type: TimeScheduleType) {
    automation.value.schedules = [...schedules.value, { type, startAt: type === 'enable' ? '07:00' : '23:00' }];
  }
  function remove(index: number) {
    automation.value.schedules = schedules.value.filter((_, i) => i !== index);
  }
</script>

<template>
  <UiCard title="Rule settings" icon="settings">
    <div class="nh-rule-setting">
      <div class="nh-rule-state">
        <span class="nh-rule-state-text">
          <b>{{ automation.enabled ? 'On' : 'Off' }}</b>
          <small class="nh-muted">{{ stateExplanation }}</small>
        </span>
        <UiToggle v-model="automation.enabled" label="Automation on" />
      </div>
    </div>

    <div class="nh-rule-setting">
      <div class="nh-rule-heading">
        <span class="nh-label">Daily schedule</span>
        <span class="nh-muted nh-rule-note">{{ scheduled ? 'Times switch this rule on and off' : 'No daily times set' }}</span>
      </div>
      <div v-for="(s, i) in schedules" :key="s.type" class="nh-sched-row">
        <span class="nh-sched-t" :class="`is-${s.type}`">{{ s.type === 'enable' ? 'Turn on at' : 'Turn off at' }}</span>
        <input v-model="s.startAt" type="time" class="nh-input" :aria-label="s.type === 'enable' ? 'Turn on at' : 'Turn off at'" />
        <UiButton size="sm" variant="ghost" icon="delete" :label="`Remove ${s.type} time`" @click="remove(i)" />
      </div>
      <div class="nh-inline nh-sched-add">
        <UiButton v-if="!hasType('enable')" size="sm" icon="add" @click="add('enable')">Turn on daily at…</UiButton>
        <UiButton v-if="!hasType('disable')" size="sm" icon="add" @click="add('disable')">Turn off daily at…</UiButton>
      </div>
      <p v-if="scheduled" class="nh-help">
        Uses the hub timezone. Changing these times saves the rule off; the schedule controls it from then on.
      </p>
    </div>

    <div class="nh-rule-setting">
      <label class="nh-label" for="auto-desc">Description</label>
      <textarea
        id="auto-desc"
        v-model="automation.description"
        class="nh-input"
        rows="2"
        placeholder="Optional — explain what this rule does"
        aria-describedby="auto-desc-help" />
      <p id="auto-desc-help" class="nh-help">Optional. Shown in the automations list.</p>
    </div>
  </UiCard>
</template>

<style scoped>
  .nh-rule-setting {
    padding-top: 0.75rem;
    margin-top: 0.75rem;
    border-top: var(--nh-border-w) solid var(--nh-border);
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }
  .nh-rule-setting:first-of-type {
    padding-top: 0;
    margin-top: 0;
    border-top: 0;
  }
  .nh-rule-state {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 0.75rem;
  }
  .nh-rule-state-text {
    display: flex;
    flex-direction: column;
    gap: 0.1rem;
    min-width: 0;
  }
  .nh-rule-state-text b {
    font-size: 0.95rem;
    font-weight: 650;
  }
  .nh-rule-state-text small {
    font-size: 0.8rem;
    line-height: 1.4;
  }
  .nh-rule-heading {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.5rem;
    flex-wrap: wrap;
  }
  .nh-rule-note {
    font-size: 0.75rem;
  }
  .nh-sched-row {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    min-width: 0;
  }
  .nh-sched-row .nh-input {
    flex: 1 1 6rem;
    min-width: 0;
  }
  .nh-sched-t {
    flex: 1 1 6.5rem;
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
    font-size: 0.82rem;
    font-weight: 600;
  }
  .nh-sched-t::before {
    content: '';
    display: inline-block;
    width: 0.55rem;
    height: 0.55rem;
    border-radius: 50%;
    background: var(--nh-ok);
    flex: none;
  }
  .nh-sched-t.is-disable::before {
    background: var(--nh-danger);
  }
  .nh-sched-add {
    margin-top: 0.1rem;
  }
  .nh-help {
    margin: 0;
    font-size: 0.78rem;
    line-height: 1.45;
  }
  @media (max-width: 640px) {
    .nh-sched-row {
      flex-wrap: wrap;
    }
    .nh-sched-row .nh-input {
      flex: 1 1 auto;
    }
  }
</style>
