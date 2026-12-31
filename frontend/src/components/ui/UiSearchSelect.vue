<script setup lang="ts">
  /*
   * Searchable single-select combobox for lists that can grow large. The trigger is an editable
   * text input (typing filters while open); the list stays inline so it works inside scrollable
   * dialogs without clipping or fixed-position measurements.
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

  let pointerDownInside = false;

  function sameValue(left: unknown, right: unknown): boolean {
    return left === right || (left != null && right != null && String(left) === String(right));
  }

  const selected = computed(() => {
    const exact = props.options.find((option) => option.value === props.modelValue);
    if (exact) return exact;
    if (props.modelValue === null || props.modelValue === undefined) return undefined;
    return props.options.find((option) => String(option.value) === String(props.modelValue));
  });
  const filtered = computed(() => {
    const needle = query.value.trim().toLowerCase();
    if (!needle) return props.options;
    return props.options.filter((option) => option.label.toLowerCase().includes(needle));
  });
  const inputValue = computed(() => (open.value ? query.value : selected.value?.label ?? ''));
  const displayIcon = computed(() => (open.value ? ICONS.search : selected.value?.icon ?? ICONS.search));
  const activeOption = computed(() =>
    activeIndex.value >= 0 ? filtered.value[activeIndex.value] : undefined
  );
  const activeDescendant = computed(() =>
    open.value && activeOption.value && !activeOption.value.disabled ? optionId(activeIndex.value) : undefined
  );
  const emptyMessage = computed(() => {
    if (filtered.value.length) return '';
    if (!query.value.trim()) return 'No options available.';
    return `No matches for “${query.value.trim()}”.`;
  });

  function optionId(index: number): string {
    return `${baseId}-option-${index}`;
  }

  function isSelected(option: SearchSelectOption): boolean {
    return selected.value === option;
  }

  /** Find the next/previous enabled option without wrapping onto disabled entries. */
  function enabledIndex(from: number, delta: 1 | -1): number {
    const list = filtered.value;
    const total = list.length;
    if (!total) return -1;
    const start = from < 0 ? (delta > 0 ? -1 : 0) : from;
    let index = start;
    for (let step = 0; step < total; step++) {
      index = (index + delta + total) % total;
      if (!list[index]?.disabled) return index;
    }
    return -1;
  }

  function firstEnabledIndex(): number {
    return filtered.value.findIndex((option) => !option.disabled);
  }

  function lastEnabledIndex(): number {
    for (let index = filtered.value.length - 1; index >= 0; index--) {
      if (!filtered.value[index]?.disabled) return index;
    }
    return -1;
  }

  function activate(index: number) {
    activeIndex.value = index;
    if (index < 0) return;
    void nextTick(() => {
      rootRef.value
        ?.querySelector<HTMLElement>(`[data-option-index="${index}"]`)
        ?.scrollIntoView({ block: 'nearest' });
    });
  }

  function openMenu() {
    if (props.disabled || open.value) return;
    open.value = true;
    query.value = '';
    const selectedIndex = filtered.value.findIndex((option) => isSelected(option) && !option.disabled);
    activate(selectedIndex >= 0 ? selectedIndex : firstEnabledIndex());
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

  function onControlClick(event: MouseEvent) {
    if (props.disabled) return;
    if (!open.value) {
      openMenu();
      return;
    }
    // Clicking the padding or chevron closes; clicking the input keeps editing the search.
    if (!(event.target as HTMLElement | null)?.closest('.nh-search-select-input')) closeMenu();
  }

  function onInput(event: Event) {
    const value = (event.target as HTMLInputElement).value;
    if (!open.value) {
      open.value = true;
      query.value = value;
      activeIndex.value = firstEnabledIndex();
      return;
    }
    query.value = value;
  }

  function onKeydown(event: KeyboardEvent) {
    if (event.isComposing) return;
    if (!open.value) {
      if (['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(event.key)) {
        event.preventDefault();
        openMenu();
      } else if (event.key.length === 1 && !event.ctrlKey && !event.metaKey && !event.altKey) {
        event.preventDefault();
        openMenu();
        query.value = event.key;
      }
      return;
    }
    if (event.key === 'ArrowDown') {
      event.preventDefault();
      activate(enabledIndex(activeIndex.value, 1));
    } else if (event.key === 'ArrowUp') {
      event.preventDefault();
      activate(enabledIndex(activeIndex.value, -1));
    } else if (event.key === 'Home') {
      event.preventDefault();
      activate(firstEnabledIndex());
    } else if (event.key === 'End') {
      event.preventDefault();
      activate(lastEnabledIndex());
    } else if (event.key === 'Enter') {
      event.preventDefault();
      if (activeOption.value && !activeOption.value.disabled) choose(activeOption.value);
    } else if (event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      closeMenu();
    } else if (event.key === 'Tab') {
      closeMenu();
    }
  }

  function onRootPointerDown() {
    pointerDownInside = true;
  }

  function onDocumentPointerUp() {
    pointerDownInside = false;
  }

  function onFocusOut(event: FocusEvent) {
    const root = rootRef.value;
    if (!root || pointerDownInside) return;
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
    if (!open.value) return;
    activate(firstEnabledIndex());
  });
  watch(
    () => props.options,
    (next, previous) => {
      if (!open.value) return;
      const previousActive = previous?.[activeIndex.value];
      if (previousActive) {
        const matched = filtered.value.findIndex((option) => sameValue(option.value, previousActive.value));
        if (matched >= 0) {
          activate(matched);
          return;
        }
      }
      if (!filtered.value.length) {
        activeIndex.value = -1;
      } else if (activeIndex.value < 0 || activeIndex.value >= filtered.value.length) {
        activate(firstEnabledIndex());
      } else if (filtered.value[activeIndex.value]?.disabled) {
        activate(enabledIndex(activeIndex.value, 1));
      }
    }
  );
  watch(
    () => [props.modelValue, props.options] as const,
    () => {
      if (props.modelValue === null || props.modelValue === undefined) return;
      if (props.options.length && !selected.value) emit('update:modelValue', null);
    }
  );
  watch(
    () => props.disabled,
    (disabled) => {
      if (disabled) closeMenu();
    }
  );

  onMounted(() => {
    document.addEventListener('pointerdown', onDocumentPointerDown);
    document.addEventListener('pointerup', onDocumentPointerUp);
    document.addEventListener('pointercancel', onDocumentPointerUp);
  });
  onBeforeUnmount(() => {
    document.removeEventListener('pointerdown', onDocumentPointerDown);
    document.removeEventListener('pointerup', onDocumentPointerUp);
    document.removeEventListener('pointercancel', onDocumentPointerUp);
  });
</script>

<template>
  <div
    ref="rootRef"
    class="nh-search-select"
    :class="{ 'is-open': open, 'is-disabled': disabled }"
    :data-popup-open="open ? 'true' : undefined"
    @pointerdown="onRootPointerDown"
    @focusout="onFocusOut"
    @keydown="onKeydown">
    <div class="nh-search-select-control" @click="onControlClick">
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
        :disabled="disabled"
        @focus="openMenu"
        @input="onInput" />
      <span class="nh-search-select-chevron" aria-hidden="true"><UiIcon name="chevronDown" /></span>
    </div>
    <div v-if="open" class="nh-search-select-panel">
      <ul :id="listId" class="nh-search-select-list" role="listbox" :aria-label="label">
        <li v-for="(option, index) in filtered" :key="`${index}:${String(option.value)}`" role="none">
          <button
            :id="optionId(index)"
            type="button"
            role="option"
            tabindex="-1"
            class="nh-search-select-option"
            :class="{ 'is-active': index === activeIndex, 'is-selected': isSelected(option) }"
            :aria-selected="isSelected(option)"
            :aria-disabled="option.disabled || undefined"
            :disabled="option.disabled"
            :data-option-index="index"
            @mousedown.prevent
            @mousemove="!option.disabled && activate(index)"
            @click="choose(option)">
            <span v-if="option.icon" class="nh-search-select-option-icon" aria-hidden="true">
              <UiIcon :path="option.icon" />
            </span>
            <span class="nh-search-select-option-label" :title="option.label">{{ option.label }}</span>
            <UiIcon v-if="isSelected(option)" name="check" class="nh-search-select-check" />
          </button>
        </li>
      </ul>
      <p class="nh-search-select-empty" :class="{ 'sr-only': !emptyMessage }" role="status" aria-live="polite">
        {{ emptyMessage }}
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
    cursor: pointer;
    transition:
      border-color var(--nh-motion),
      box-shadow var(--nh-motion);
  }
  .nh-search-select-control:focus-within {
    border-color: var(--nh-accent);
    outline: 2px solid var(--nh-focus);
    outline-offset: 1px;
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
  .nh-search-select-input:focus-visible {
    outline: none;
  }
  .nh-search-select-input:disabled {
    cursor: not-allowed;
  }
  .nh-search-select.is-disabled .nh-search-select-control {
    opacity: 0.55;
    cursor: not-allowed;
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
  @media (forced-colors: active) {
    .nh-search-select-control:focus-within {
      outline: 2px solid Highlight;
      outline-offset: 1px;
    }
    .nh-search-select-option.is-active {
      outline: 2px solid Highlight;
      outline-offset: -2px;
    }
    .nh-search-select-option.is-selected {
      border-color: Highlight;
    }
    .nh-search-select-check {
      color: Highlight;
    }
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
