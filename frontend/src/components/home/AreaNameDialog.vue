<script setup lang="ts">
  /* Create or edit a Home section's name and own icon, with inline validation. */
  import { computed, ref, watch } from 'vue';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiField from '@/components/ui/UiField.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import { sectionIconPath } from '@/components/ui/icons';
  import { isNewSectionIcon, SECTION_ICON_OPTIONS, sectionIconName, type SectionIconName } from '@/domain/groups';

  const props = defineProps<{
    open: boolean;
    current?: string;
    currentIcon?: string;
    busy?: boolean;
    serverError?: string | null;
    validate: (name: string, current?: string) => string | null;
  }>();
  const emit = defineEmits<{ (e: 'close'): void; (e: 'save', name: string, icon: SectionIconName): void }>();

  const name = ref('');
  const icon = ref<SectionIconName>('home');
  const error = ref<string | null>(null);
  const displayError = computed(() => error.value ?? props.serverError ?? null);
  const selectedLabel = computed(
    () => SECTION_ICON_OPTIONS.find((option) => option.value === icon.value)?.label ?? 'Home'
  );
  watch(
    () => props.open,
    (open) => {
      if (!open) return;
      name.value = props.current ?? '';
      icon.value = sectionIconName(props.currentIcon);
      error.value = null;
    }
  );

  function submit() {
    error.value = props.validate(name.value, props.current);
    if (error.value) return;
    emit('save', name.value.trim(), icon.value);
  }
</script>

<template>
  <UiDialog :open="open" :title="current ? 'Edit section' : 'New section'" @close="emit('close')">
    <form id="section-name-form" @submit.prevent="submit">
      <UiField
        label="Section name"
        for="section-name"
        :error="displayError"
        help="For example Kitchen, Upstairs or Services.">
        <input
          id="section-name"
          v-model="name"
          class="nh-input"
          autocomplete="off"
          maxlength="60"
          :disabled="busy"
          autofocus
          :aria-invalid="!!displayError || undefined"
          :aria-describedby="displayError ? 'section-name-err' : 'section-name-help'" />
      </UiField>
      <div class="nh-section-icon-field">
        <div class="nh-section-icon-head">
          <span class="nh-label">Section icon</span>
          <span class="nh-muted">{{ selectedLabel }}</span>
        </div>
        <div class="nh-section-icon-picker" role="group" aria-label="Choose section icon">
          <button
            v-for="choice in SECTION_ICON_OPTIONS"
            :key="choice.value"
            type="button"
            class="nh-section-icon-choice"
            :class="{ 'is-new': isNewSectionIcon(choice.value) }"
            :aria-pressed="icon === choice.value"
            :aria-label="choice.label"
            :aria-description="isNewSectionIcon(choice.value) ? 'New section icon' : undefined"
            :title="isNewSectionIcon(choice.value) ? `${choice.label} (new)` : choice.label"
            :disabled="busy"
            @click="icon = choice.value">
            <UiIcon :path="sectionIconPath(choice.value)" />
          </button>
        </div>
      </div>
    </form>
    <template #footer>
      <UiButton :disabled="busy" @click="emit('close')">Cancel</UiButton>
      <UiButton variant="primary" type="submit" form="section-name-form" :disabled="busy">
        {{ current ? 'Save changes' : 'Create section' }}
      </UiButton>
    </template>
  </UiDialog>
</template>

<style scoped>
  .nh-section-icon-field {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    margin-top: 0.9rem;
  }
  .nh-section-icon-head {
    display: flex;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.5rem;
  }
  .nh-section-icon-head .nh-muted {
    font-size: 0.72rem;
  }
  .nh-section-icon-picker {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(2.4rem, 1fr));
    gap: 0.35rem;
    padding: 0.5rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
  }
  .nh-section-icon-choice {
    position: relative;
    display: grid;
    place-items: center;
    width: 2.4rem;
    height: 2.4rem;
    padding: 0;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    cursor: pointer;
  }
  .nh-section-icon-choice.is-new::after {
    content: '';
    position: absolute;
    top: 0.28rem;
    right: 0.28rem;
    width: 0.28rem;
    height: 0.28rem;
    border-radius: 50%;
    background: var(--nh-accent);
    opacity: 0.7;
  }
  .nh-section-icon-choice:hover:not(:disabled) {
    color: var(--nh-text);
    border-color: var(--nh-border-strong);
  }
  .nh-section-icon-choice[aria-pressed='true'] {
    background: var(--nh-accent-soft);
    border-color: var(--nh-accent);
    color: var(--nh-accent-strong);
  }
  .nh-section-icon-choice:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: 1px;
  }
  .nh-section-icon-choice :deep(.nh-ic) {
    width: 1.15rem;
    height: 1.15rem;
  }
  @media (pointer: coarse) {
    .nh-section-icon-picker {
      grid-template-columns: repeat(auto-fill, minmax(var(--nh-touch-h), 1fr));
    }
    .nh-section-icon-choice {
      width: var(--nh-touch-h);
      height: var(--nh-touch-h);
    }
  }
</style>
