<script setup lang="ts">
  /*
   * One trigger as When → Only if → Then (spec 007, spec 123). Device triggers expose
   * the event value through their matching expose condition, so choosing a property and
   * value is one sentence; legacy triggers with conditions on other properties keep
   * "changes" semantics. Per-field errors and warnings render inline.
   */
  import { computed, ref, watch } from 'vue';
  import { Device } from '@/types/device';
  import {
    AutomationTrigger,
    ConditionType,
    SunEventType,
    SunEventTypes,
    isIntegrationTrigger,
    isSunTrigger,
  } from '@/types/automation.type';
  import { createActionFromType, createConditionFromType } from '@/contracts/automations';
  import {
    Issue,
    IntegrationSignalPatch,
    applyIntegrationTriggerPatch,
    issuesUnder,
    matchingEventCondition,
    matchingIntegrationCondition,
    newSunTrigger,
    parseSunOffsetDraft,
    setDeviceTriggerProperty,
    shouldSyncSunOffsetDraft,
  } from '@/domain/automation';
  import IntegrationSignalFields from './IntegrationSignalFields.vue';
  import { moveItem } from '@/domain/dashboard';
  import UiSelect from '@/components/ui/UiSelect.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiSegmented from '@/components/ui/UiSegmented.vue';
  import ExposeValueInput from './ExposeValueInput.vue';
  import ConditionRow from './ConditionRow.vue';
  import ActionCard from './ActionCard.vue';
  import IssueText from './IssueText.vue';
  import { comparisonOptions, exposeOptions, notConfig } from './options';

  const props = defineProps<{
    automationDevice: Device | undefined;
    path: string;
    errors: Issue[];
    warnings: Issue[];
    index: number;
    count: number;
    canRun: boolean;
  }>();
  defineEmits<{ (e: 'move', to: number): void; (e: 'remove'): void; (e: 'run'): void }>();
  const trigger = defineModel<AutomationTrigger>({ required: true });

  const open = ref(true);
  const bodyId = computed(() => `trigger-body-${props.index}`);
  const ownWarnings = computed(() => issuesUnder(props.warnings, props.path));

  const isSun = computed(() => isSunTrigger(trigger.value));
  const isIntegration = computed(() => isIntegrationTrigger(trigger.value));
  const triggerKind = computed(() => (isIntegration.value ? 'integration' : isSun.value ? 'sun' : 'deviceTrigger'));
  const triggerKindOptions = [
    { value: 'deviceTrigger', label: 'This device changes' },
    { value: 'sun', label: 'Sun or twilight' },
    { value: 'integration', label: 'An integration changes' },
  ] as const;

  /**
   * The condition matching the trigger's primary input, rendered as the WHEN comparison
   * instead of repeating as an Only-if row. Sun triggers use neither compare row.
   */
  const deviceEventMatch = computed(() =>
    isSun.value || isIntegration.value ? undefined : matchingEventCondition(trigger.value)
  );
  const integrationEventMatch = computed(() =>
    isIntegration.value ? matchingIntegrationCondition(trigger.value) : undefined
  );
  const eventConditionIndex = computed(() => deviceEventMatch.value?.index ?? integrationEventMatch.value?.index);
  const eventExpose = computed(() =>
    deviceEventMatch.value ? props.automationDevice?.exposes[deviceEventMatch.value.condition.name] : undefined
  );
  const eventOperators = computed(() => comparisonOptions(eventExpose.value));

  /** Other conditions with their real array indexes; the event condition stays in place. */
  const conditionEntries = computed(() =>
    trigger.value.conditions
      .map((condition, index) => ({ condition, index }))
      .filter(({ index }) => index !== eventConditionIndex.value)
  );
  const conditionCount = computed(() => conditionEntries.value.length);
  const onlyIfHint = computed(() =>
    !isSun.value && !isIntegration.value && !deviceEventMatch.value && !conditionCount.value
      ? 'Needed for automatic runs'
      : 'Optional extra checks'
  );

  const sunEventOptions = [
    { value: 'sunrise', label: 'Sunrise' },
    { value: 'sunset', label: 'Sunset' },
    { value: 'dawn', label: 'Dawn (first light)' },
    { value: 'dusk', label: 'Dusk (last light)' },
  ];

  const hasError = (path: string) => props.errors.some((e) => e.path === `${props.path}.${path}`);
  const eventValueInvalid = computed(() =>
    deviceEventMatch.value ? hasError(`conditions.${deviceEventMatch.value.index}.value`) : false
  );

  /** Switching WHEN kind resets only the WHEN fields; conditions/actions are kept. */
  function setTriggerKind(kind: unknown) {
    if (kind === 'sun') {
      const event = trigger.value.event && SunEventTypes.includes(trigger.value.event) ? trigger.value.event : 'sunset';
      const fresh = newSunTrigger(event);
      trigger.value.type = fresh.type;
      trigger.value.event = fresh.event;
      trigger.value.name = fresh.name;
      trigger.value.offsetMinutes = trigger.value.offsetMinutes ?? fresh.offsetMinutes;
      delete trigger.value.instanceId;
      delete trigger.value.signal;
    } else if (kind === 'integration') {
      trigger.value.type = 'integration';
      trigger.value.name = '';
      trigger.value.instanceId = '';
      trigger.value.signal = '';
      delete trigger.value.event;
      delete trigger.value.offsetMinutes;
    } else {
      trigger.value.type = 'deviceTrigger';
      trigger.value.name = '';
      delete trigger.value.event;
      delete trigger.value.offsetMinutes;
      delete trigger.value.instanceId;
      delete trigger.value.signal;
    }
  }

  function setSunEvent(event: unknown) {
    const kind = event as SunEventType;
    trigger.value.event = kind;
    trigger.value.name = kind;
  }

  /** Applies a full integration fields patch to the trigger and its inline comparison. */
  function applyIntegrationPatch(patch: IntegrationSignalPatch) {
    applyIntegrationTriggerPatch(trigger.value, patch);
  }

  function setProperty(name: unknown) {
    const property = String(name);
    if (trigger.value.name === property) return;
    setDeviceTriggerProperty(trigger.value, property);
  }

  function setEventEquality(equality: unknown) {
    if (deviceEventMatch.value) deviceEventMatch.value.condition.equality = String(equality);
  }

  function setEventValue(value: unknown) {
    if (deviceEventMatch.value) deviceEventMatch.value.condition.value = value;
  }

  const addCondition = (type: ConditionType) => trigger.value.conditions.push(createConditionFromType(type));
  /** Move two visible Only-if conditions while leaving the WHEN event condition in its slot. */
  function moveCondition(fromPosition: number, toPosition: number) {
    const from = conditionEntries.value[fromPosition]?.index;
    const to = conditionEntries.value[toPosition]?.index;
    if (from === undefined || to === undefined) return;
    const next = [...trigger.value.conditions];
    [next[from], next[to]] = [next[to], next[from]];
    trigger.value.conditions = next;
  }
  function removeCondition(position: number) {
    const index = conditionEntries.value[position]?.index;
    if (index !== undefined) trigger.value.conditions.splice(index, 1);
  }

  const addAction = () => trigger.value.actions.push(createActionFromType('trigger'));
  const moveAction = (from: number, to: number) => (trigger.value.actions = moveItem(trigger.value.actions, from, to));
  const removeAction = (index: number) => trigger.value.actions.splice(index, 1);

  // A string draft is required for negative offsets: binding NaN into a
  // type=number input makes the browser clear the field while the user is
  // typing "-" (review H2). The draft keeps the keystrokes; the trigger
  // carries the parsed value (NaN while incomplete, so validation shows).
  const offsetDraft = ref(String(trigger.value.offsetMinutes ?? 0));
  watch(
    () => trigger.value.offsetMinutes,
    (value) => {
      // Never write NaN back into the input (it would sanitize to "" and
      // wipe a typed "-"); the user's keystrokes own the draft while the
      // parsed value is non-finite (review N1).
      if (!shouldSyncSunOffsetDraft(offsetDraft.value, value)) return;
      offsetDraft.value = value === undefined ? '' : String(value);
    }
  );

  function setSunOffset(event: Event) {
    const raw = (event.target as HTMLInputElement).value;
    offsetDraft.value = raw;
    trigger.value.offsetMinutes = parseSunOffsetDraft(raw);
  }
</script>

<template>
  <section class="nh-trig" :class="{ 'has-err': errors.some((e) => e.path === path || e.path.startsWith(`${path}.`)), 'is-collapsed': !open }" :aria-label="`Trigger ${index + 1}`">
    <header class="nh-trig-head">
      <button type="button" class="nh-trig-toggle" :aria-expanded="open" :aria-controls="bodyId" @click="open = !open">
        <UiIcon :name="open ? 'chevronDown' : 'chevronRight'" />
        <b>Trigger {{ index + 1 }}</b>
      </button>
      <span class="nh-trig-tools">
        <UiButton v-if="canRun" size="sm" icon="run" @click="$emit('run')">Run now</UiButton>
        <UiButton size="sm" variant="ghost" icon="moveUp" label="Move trigger up" :disabled="index === 0" @click="$emit('move', index - 1)" />
        <UiButton size="sm" variant="ghost" icon="moveDown" label="Move trigger down" :disabled="index === count - 1" @click="$emit('move', index + 1)" />
        <UiButton size="sm" variant="ghost" icon="delete" label="Delete trigger" @click="$emit('remove')" />
      </span>
    </header>

    <div v-show="open" :id="bodyId" class="nh-flow">
      <section class="nh-block is-when" aria-label="When this trigger starts">
        <div class="nh-step-head">
          <span class="nh-step-tag">When</span>
          <span class="nh-step-hint">Start this trigger</span>
        </div>
        <div class="nh-block-body">
          <UiSegmented
            class="nh-trig-kind"
            :model-value="triggerKind"
            :options="triggerKindOptions"
            label="What starts this trigger"
            @update:model-value="setTriggerKind" />

          <template v-if="isIntegration">
            <div class="nh-sentence-row nh-integration-when">
              <span class="nh-src is-integration"><UiIcon name="integration" />Integration</span>
              <IntegrationSignalFields
                mode="trigger"
                :instance-id="trigger.instanceId"
                :signal="trigger.signal"
                :equality="integrationEventMatch?.condition.equality"
                :value="integrationEventMatch?.condition.value"
                @change="applyIntegrationPatch" />
            </div>
            <p class="nh-help">
              Starts when this fresh integration value changes and matches the check above. Missing or stale values
              never run it; a rule can be saved before any data has arrived.
            </p>
            <IssueText :issues="errors" :path="`${path}.instanceId`" />
            <IssueText :issues="errors" :path="`${path}.signal`" />
            <IssueText :issues="errors" :path="`${path}.name`" />
            <template v-if="integrationEventMatch">
              <IssueText :issues="errors" :path="`${path}.conditions.${integrationEventMatch.index}.instanceId`" />
              <IssueText :issues="errors" :path="`${path}.conditions.${integrationEventMatch.index}.signal`" />
              <IssueText :issues="errors" :path="`${path}.conditions.${integrationEventMatch.index}.equality`" />
              <IssueText :issues="errors" :path="`${path}.conditions.${integrationEventMatch.index}.value`" />
            </template>
          </template>

          <template v-else-if="!isSun">
            <div class="nh-sentence-row">
              <span class="nh-src"><UiIcon name="devices" />{{ automationDevice?.friendly_name ?? 'This device' }}</span>
              <UiSelect
                :model-value="trigger.name"
                :options="exposeOptions(automationDevice, notConfig, trigger.name)"
                label="Property that starts this trigger"
                placeholder="Choose what changes"
                :invalid="hasError('name')"
                @update:model-value="setProperty" />
              <template v-if="deviceEventMatch">
                <UiSelect
                  class="nh-op-select"
                  :model-value="deviceEventMatch.condition.equality"
                  :options="eventOperators"
                  label="How the trigger value is checked"
                  @update:model-value="setEventEquality" />
                <ExposeValueInput
                  :model-value="deviceEventMatch.condition.value"
                  :expose="eventExpose"
                  label="Trigger value"
                  :invalid="eventValueInvalid"
                  :disabled="!trigger.name"
                  @update:model-value="setEventValue" />
              </template>
              <span v-else class="nh-muted">changes</span>
            </div>
            <p v-if="deviceEventMatch" class="nh-help">The hub checks this value before running the actions. Add more checks under Only if.</p>
            <p v-else-if="trigger.conditions.length" class="nh-help">Runs when this property changes. The conditions under Only if must also be true.</p>
            <p v-else class="nh-help">The hub only runs device triggers that have a condition. Add one under Only if; until then, run it by hand.</p>
            <IssueText :issues="errors" :path="`${path}.name`" />
            <IssueText v-if="deviceEventMatch" :issues="errors" :path="`${path}.conditions.${deviceEventMatch.index}.name`" />
            <IssueText v-if="deviceEventMatch" :issues="errors" :path="`${path}.conditions.${deviceEventMatch.index}.value`" />
          </template>

          <template v-else>
            <div class="nh-sentence-row">
              <span class="nh-src"><UiIcon name="clock" />Sun</span>
              <UiSelect
                :model-value="trigger.event ?? 'sunset'"
                :options="sunEventOptions"
                label="Sun event"
                :invalid="hasError('event')"
                @update:model-value="setSunEvent" />
              <label class="nh-offset">
                <span class="nh-muted">minutes offset</span>
                <input
                  type="number"
                  class="nh-input"
                  min="-720"
                  max="720"
                  step="1"
                  :value="offsetDraft"
                  aria-label="Offset in minutes from the sun event (negative is before)"
                  :aria-invalid="hasError('offsetMinutes') || undefined"
                  @input="setSunOffset" />
              </label>
            </div>
            <p class="nh-help">
              Uses the saved place in <RouterLink to="/settings?section=general">Settings → Hub &amp; MQTT</RouterLink>.
              Negative minutes are before the event; a saved place is required for this trigger to fire.
            </p>
            <IssueText :issues="errors" :path="`${path}.event`" />
            <IssueText :issues="errors" :path="`${path}.offsetMinutes`" />
          </template>
        </div>
      </section>

      <section class="nh-block is-if" aria-label="Only if these conditions are true">
        <div class="nh-step-head">
          <span class="nh-step-tag">Only if</span>
          <span class="nh-step-hint">{{ onlyIfHint }}</span>
        </div>
        <div class="nh-block-body">
          <p v-if="!conditionCount && (deviceEventMatch || integrationEventMatch)" class="nh-muted nh-block-note">
            No extra checks. It runs whenever the check above matches.
          </p>
          <p v-else-if="!conditionCount && isSun" class="nh-muted nh-block-note">
            The sun timer starts this trigger on its own. Add a condition if it should only run sometimes.
          </p>
          <p v-else-if="!conditionCount && isIntegration" class="nh-muted nh-block-note">
            No extra checks. It runs whenever this integration value changes.
          </p>
          <p v-else-if="!conditionCount" class="nh-muted nh-block-note">
            No conditions yet. Add a value condition or time window so the hub can run this trigger automatically.
          </p>
          <ConditionRow
            v-for="(entry, i) in conditionEntries"
            :key="entry.index"
            v-model="trigger.conditions[entry.index]"
            :device="automationDevice"
            :path="`${path}.conditions.${entry.index}`"
            :issues="errors"
            :index="i"
            :count="conditionCount"
            @move="moveCondition(i, $event)"
            @remove="removeCondition(i)" />
          <p v-if="conditionCount > 1" class="nh-help">All conditions must be true.</p>
          <div class="nh-inline nh-add-row">
            <UiButton size="sm" icon="add" @click="addCondition('expose')">Add value condition</UiButton>
            <UiButton size="sm" icon="clock" @click="addCondition('time')">Add time window</UiButton>
            <UiButton size="sm" icon="integration" @click="addCondition('integration')">Add integration condition</UiButton>
          </div>
        </div>
      </section>

      <section class="nh-block is-then" aria-label="Then run these actions">
        <div class="nh-step-head">
          <span class="nh-step-tag">Then</span>
          <span class="nh-step-hint">Actions run in order</span>
        </div>
        <div class="nh-block-body">
          <ActionCard
            v-for="(a, i) in trigger.actions"
            :key="i"
            v-model="trigger.actions[i]"
            :automation-device="automationDevice"
            :path="`${path}.actions.${i}`"
            :issues="errors"
            :index="i"
            :count="trigger.actions.length"
            @move="moveAction(i, $event)"
            @remove="removeAction(i)" />
          <IssueText :issues="errors" :path="`${path}.actions`" />
          <div class="nh-inline nh-add-row">
            <UiButton size="sm" icon="add" @click="addAction">Add action</UiButton>
          </div>
        </div>
      </section>
    </div>

    <ul v-if="ownWarnings.length" class="nh-warn-list">
      <li v-for="w in ownWarnings" :key="w.path + w.message"><UiIcon name="warn" />{{ w.message }}</li>
    </ul>
  </section>
</template>
