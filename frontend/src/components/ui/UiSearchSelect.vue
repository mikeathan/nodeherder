<script setup lang="ts">
  /*
   * Searchable single-select combobox for lists that can grow large. The trigger is a text input
   * (type to filter while open); the list stays inline so it works inside scrollable dialogs
   * without clipping or fixed-position measurements.
   */
  import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue';
  import UiIcon from './UiIcon.vue';
  import { ICONS } from './icons';
  import type { SearchSelectOption } from '@/types/select.type';

  const props = withDefaults(
    defineProps<{
      modelValue: unknown;
      options: readonly SearchSelectOption[];
      placeholder?: string;
      searchPlaceholder?: string;
      label?: string;
      id?: string;
      disabled?: boolean;
    }>(),
    { placeholder: 'Choose…', searchPlaceholder: 'Search…' }
  );
  const emit = defineEmits<{ (e: 'update:modelValue', value: unknown): void }>();

  const baseId = useId();
  const listId = `${baseId}-list`;
  const rootRef = ref<HTMLElement | null>(null);
  const inputRef = ref<HTMLInputElement | null>(null);
  const open = ref(false);
  const query = ref('');
  const activeIndex = ref(0);

  function sameValue(left: unknown, right: unknown): boolean {
    return left === right || (left != null && right != null && String(left) === String(right));
  }

  const selected = computed(() => props.options.find((option) => sameValue(option.value, props.modelValue)));
  const filtered = computed(() => {
    const needle = query.value.trim().toLowerCase();
    if (!needle) return props.options;
    return props.options.filter((option) => option.label.toLowerCase().includes(needle));
  });
  const inputValue = computed(() => (open.value ? query.value : selected.value?.label ?? ''));
  const displayIcon = computed(() => (open.value ? ICONS.search : selected.value?.icon ?? ICONS.search));
  const activeDescendant = computed(() =>
    open.value && filtered.value[activeIndex.value] ? optionId(activeIndex.value) : undefined
  );

  function optionId(index: number): string {
    return `${baseId}-option-${index}`;
  }

  function openMenu() {
    if (props.disabled || open.value) return;
    open.value = true;
    query.value = '';
    const selectedIndex = filtered.value.findIndex((option) => sameValue(option.value, props.modelValue));
    activeIndex.value = selectedIndex >= 0 ? selectedIndex : 0;
    void nextTick(() => inputRef.value?.focus());
  }

  function closeMenu() {
    open.value = false;
    query.value = '';
    activeIndex.value = 0;
  }

  function choose(option: SearchSelectOption) {
    if (option.disabled) return;
    emit('update:modelValue', option.value);
    closeMenu();
  }

  function moveActive(delta: number) {
    const total = filtered.value.length;
    if (!total) return;
    activeIndex.value = (activeIndex.value + delta + total) % total;
    void nextTick(() => {
      rootRef.value
        ?.querySelector<HTMLElement>(`[data-option-index="${activeIndex.value}"]`)
        ?.scrollIntoView({ block: 'nearest' });
    });
  }

  function onInput(event: Event) {
    query.value = (event.target as HTMLInputElement).value;
  }

  function onKeydown(event: KeyboardEvent) {
    if (event.isComposing) return;
    if (!open.value) {
      if (['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(event.key)) {
        event.preventDefault();
        openMenu();
      }
      return;
    }
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      moveActive(1);
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      moveActive(-1);
    } else if (event.key === 'Home') {
      event.preventDefault();
      activeIndex.value = 0;
    } else if (event.key === 'End') {
      event.preventDefault();
      activeIndex.value = Math.max(0, filtered.value.length - 1);
    } else if (event.key === 'Enter') {
      event.preventDefault();
      const option = filtered.value[activeIndex.value];
      if (option) choose(option);
    } else if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      closeMenu();
    }
  }

  function onFocusOut(event: FocusEvent) {
    const root = rootRef.value;
    if (!root) return;
    const next = event.relatedTarget as Node | null;
    if (next && root.contains(next)) return;
    closeMenu();
  }

  function onDocumentPointerDown(event: PointerEvent) {
    if (!open.value) return;
    const root = rootRef.value;
    if (root && event.target instanceof Node && root.contains(event.target)) return;
    closeMenu();
  }

  watch(query, () => {
    activeIndex.value = 0;
  });
  watch(
    () => props.options,
    () => {
      if (!open.value) return;
      if (!filtered.value.length) activeIndex.value = 0;
      else if (activeIndex.value >= filtered.value.length) activeIndex.value = filtered.value.length - 1;
    }
  );
  watch(
    () => props.disabled,
    (disabled) => {
      if (disabled) closeMenu();
    }
  );

  onMounted(() => document.addEventListener('pointerdown', onDocumentPointerDown));
  onBeforeUnmount(() => document.removeEventListener('pointerdown', onDocumentPointerDown));
</script>

<template>
  <div ref="rootRef" class="nh-search-select" :class="{ 'is-open': open, 'is-disabled': disabled }" @focusout="onFocusOut">
    <div class="nh-search-select-control">
      <span class="nh-search-select-leading" aria-hidden="true">
        <UiIcon :path="displayIcon" />
      </span>
      <input
        :id="id"
        ref="inputRef"
        class="nh-search-select-input"
        type="text"
        role="combobox"
        autocomplete="off"
        spellcheck="false"
        :value="inputValue"
        :placeholder="open ? searchPlaceholder : placeholder"
        :aria-label="label"
        aria-autocomplete="list"
        aria-haspopup="listbox"
        :aria-expanded="open ? 'true' : 'false'"
        :aria-controls="open ? listId : undefined"
        :aria-activedescendant="activeDescendant"
        :data-popup-open="open ? 'true' : undefined"
        :readonly="!open"
        :disabled="disabled"
        @click="openMenu"
        @focus="openMenu"
        @input="onInput"
        @keydown="onKeydown" />
      <span class="nh-search-select-chevron" aria-hidden="true"><UiIcon name="chevronDown" /></span>
    </div>
    <div v-if="open" class="nh-search-select-panel">
      <ul :id="listId" class="nh-search-select-list" role="listbox" :aria-label="label">
        <li v-for="(option, index) in filtered" :key="String(option.value)" role="none">
          <button
            :id="optionId(index)"
            type="button"
            role="option"
            tabindex="-1"
            class="nh-search-select-option"
            :class="{ 'is-active': index === activeIndex, 'is-selected': sameValue(option.value, modelValue) }"
            :aria-selected="sameValue(option.value, modelValue)"
            :disabled="option.disabled"
            :data-option-index="index"
            @mousedown.prevent
            @mousemove="activeIndex = index"
            @click="choose(option)">
            <span v-if="option.icon" class="nh-search-select-option-icon" aria-hidden="true">
              <UiIcon :path="option.icon" />
            </span>
            <span class="nh-search-select-option-label">{{ option.label }}</span>
            <UiIcon v-if="sameValue(option.value, modelValue)" name="check" class="nh-search-select-check" />
          </button>
        </li>
      </ul>
      <p v-if="!filtered.length" class="nh-search-select-empty" role="status">
        No matches for “{{ query.trim() }}”.
      </p>
    </div>
  </div>
</template>

<style scoped>
  .nh-search-select {
    position: relative;
    min-width: 0;
  }
  .nh-search-select-control {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    min-height: var(--nh-ctl-h);
    padding: 0 0.55rem 0 0.65rem;
    border: var(--nh-border-w) solid var(--nh-border-strong);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    transition:
      border-color var(--nh-motion),
      box-shadow var(--nh-motion);
  }
  .nh-search-select-control:focus-within {
    border-color: var(--nh-accent);
    box-shadow: 0 0 0 3px var(--nh-accent-soft);
    outline: none;
  }
  .nh-search-select-leading,
  .nh-search-select-chevron {
    display: inline-grid;
    place-items: center;
    flex: none;
    color: var(--nh-text-muted);
    pointer-events: none;
  }
  .nh-search-select-leading .nh-ic {
    width: 1rem;
    height: 1rem;
  }
  .nh-search-select.is-open .nh-search-select-leading {
    color: var(--nh-accent-strong);
  }
  .nh-search-select-chevron .nh-ic {
    width: 0.9rem;
    height: 0.9rem;
    transition: transform var(--nh-motion);
  }
  .nh-search-select.is-open .nh-search-select-chevron .nh-ic {
    transform: rotate(180deg);
  }
  .nh-search-select-input {
    flex: 1;
    min-width: 0;
    height: calc(var(--nh-ctl-h) - 2px);
    padding: 0;
    border: 0;
    outline: none;
    background: transparent;
    color: var(--nh-text);
    font-size: 0.9rem;
    cursor: pointer;
  }
  .nh-search-select.is-open .nh-search-select-input {
    cursor: text;
  }
  .nh-search-select-input::placeholder {
    color: var(--nh-text-muted);
    opacity: 1;
  }
  .nh-search-select-input:disabled {
    cursor: not-allowed;
  }
  .nh-search-select.is-disabled .nh-search-select-control {
    opacity: 0.55;
  }
  .nh-search-select-panel {
    margin-top: 0.35rem;
    overflow: hidden;
    border: var(--nh-border-w) solid var(--nh-border-strong);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    box-shadow: var(--nh-shadow-2);
  }
  .nh-search-select-list {
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    max-height: min(16rem, 38dvh);
    margin: 0;
    padding: 0.35rem;
    overflow: auto;
    list-style: none;
  }
  .nh-search-select-option {
    display: flex;
    align-items: center;
    gap: 0.55rem;
    width: 100%;
    min-height: 2.35rem;
    padding: 0.3rem 0.5rem;
    border: var(--nh-border-w) solid transparent;
    border-radius: var(--nh-radius-s);
    background: transparent;
    color: var(--nh-text);
    font: 500 0.84rem/1.25 var(--nh-font-ui);
    text-align: left;
    cursor: pointer;
  }
  .nh-search-select-option:hover:not(:disabled),
  .nh-search-select-option.is-active {
    background: var(--nh-surface-2);
  }
  .nh-search-select-option.is-selected {
    color: var(--nh-accent-strong);
    background: var(--nh-accent-soft);
  }
  .nh-search-select-option:disabled {
    cursor: not-allowed;
    opacity: 0.55;
  }
  .nh-search-select-option-icon {
    display: inline-grid;
    place-items: center;
    flex: none;
    width: 1.7rem;
    height: 1.7rem;
    border-radius: 50%;
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
  }
  .nh-search-select-option.is-selected .nh-search-select-option-icon {
    background: color-mix(in srgb, var(--nh-accent) 14%, var(--nh-surface));
    color: var(--nh-accent-strong);
  }
  .nh-search-select-option-icon .nh-ic {
    width: 0.9rem;
    height: 0.9rem;
  }
  .nh-search-select-option-label {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nh-search-select-check {
    flex: none;
    width: 0.9rem;
    height: 0.9rem;
    color: var(--nh-accent-strong);
  }
  .nh-search-select-empty {
    margin: 0;
    padding: 0.7rem 0.75rem;
    border-top: var(--nh-border-w) solid var(--nh-border);
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
  @media (pointer: coarse) {
    .nh-search-select-control {
      min-height: var(--nh-touch-h);
    }
    .nh-search-select-input {
      height: calc(var(--nh-touch-h) - 2px);
      /* 16px avoids iOS Safari focus zoom on the searchable input. */
      font-size: 1rem;
    }
    .nh-search-select-option {
      min-height: var(--nh-touch-h);
    }
  }
</style>
