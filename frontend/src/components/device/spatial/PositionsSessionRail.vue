<script setup lang="ts">
  import { nextTick, onMounted, ref, watch } from 'vue';
  import type { SpatialSession } from '@/services/spatial-history.service';
  import {
    RECORDINGS_EMPTY_COPY,
    RECORDINGS_LOADING_COPY,
    railMetaLabel,
    railTimeLabel,
  } from '@/domain/spatial/positions-labels';

  const props = defineProps<{
    /** Newest first; the caller owns ordering. */
    sessions: readonly SpatialSession[];
    selectedId: string;
    /** Requested but not yet loaded; shown as pending, never as confirmed. */
    pendingId?: string;
    /** Preset span, so long ranges show the date on each row. */
    spanMs: number;
    loading?: boolean;
  }>();
  const emit = defineEmits<{ select: [id: string] }>();

  const root = ref<HTMLElement | null>(null);
  const when = (session: SpatialSession): string => railTimeLabel(session, props.spanMs);
  const meta = (session: SpatialSession): string => railMetaLabel(session);

  /** Nearest ancestor that actually scrolls vertically; page containers are never included. */
  function scrollParent(element: HTMLElement): HTMLElement | null {
    let node = element.parentElement;
    while (node) {
      if (node === document.body || node.classList.contains('nh-app-main')) return null;
      const style = window.getComputedStyle(node);
      if (/(auto|scroll)/.test(style.overflowY) && node.scrollHeight > node.clientHeight + 1) {
        return node;
      }
      node = node.parentElement;
    }
    return null;
  }

  /**
   * Keeps the selected row visible inside the rail or sheet without moving the page. Only the
   * nearest scrolling ancestor's scrollTop is adjusted, so selecting during continuous playback
   * cannot jump the document.
   */
  async function revealSelected(): Promise<void> {
    await nextTick();
    const row = root.value?.querySelector<HTMLElement>('.nh-session-row.is-selected');
    if (!row) return;
    const scroller = scrollParent(row);
    if (!scroller) return;
    const rowBox = row.getBoundingClientRect();
    const box = scroller.getBoundingClientRect();
    const margin = 6;
    if (rowBox.top < box.top + margin) {
      scroller.scrollTop -= box.top + margin - rowBox.top;
    } else if (rowBox.bottom > box.bottom - margin) {
      scroller.scrollTop += rowBox.bottom - box.bottom + margin;
    }
  }

  watch([() => props.selectedId, () => props.sessions], revealSelected, { flush: 'post' });
  onMounted(revealSelected);
</script>

<template>
  <div ref="root" class="nh-session-rail">
    <p v-if="loading && !sessions.length" class="nh-muted nh-session-empty" role="status">
      {{ RECORDINGS_LOADING_COPY }}
    </p>
    <ol v-else-if="sessions.length" class="nh-session-list" aria-label="Recorded sessions">
      <li v-for="session in sessions" :key="session.id">
        <button
          type="button"
          class="nh-session-row"
          :class="{
            'is-selected': session.id === selectedId,
            'is-pending': session.id === pendingId && session.id !== selectedId,
          }"
          :aria-pressed="session.id === selectedId"
          :aria-busy="session.id === pendingId || undefined"
          :data-session-id="session.id"
          @click="emit('select', session.id)">
          <span class="nh-session-when">{{ when(session) }}</span>
          <span v-if="session.capped" class="nh-chip is-warn nh-session-capped">capped</span>
          <span class="nh-session-meta">{{ meta(session) }}</span>
        </button>
      </li>
    </ol>
    <p v-else class="nh-muted nh-session-empty">
      {{ RECORDINGS_EMPTY_COPY }}
    </p>
  </div>
</template>

<style scoped>
  .nh-session-list {
    display: grid;
    gap: 0.3rem;
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .nh-session-row {
    position: relative;
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 0.05rem 0.4rem;
    width: 100%;
    min-height: 2.75rem;
    padding: 0.4rem 0.55rem 0.4rem 0.7rem;
    border: 1px solid var(--nh-border);
    border-radius: var(--nh-radius-s);
    background: transparent;
    color: inherit;
    text-align: start;
    cursor: pointer;
    transition:
      border-color var(--nh-motion),
      background var(--nh-motion);
  }
  .nh-session-row:hover {
    border-color: var(--nh-border-strong);
    background: var(--nh-surface-2);
  }
  /* Quiet tint plus a leading bar: the selected row reads as current without boxing it twice. */
  .nh-session-row.is-selected {
    border-color: color-mix(in srgb, var(--nh-accent) 55%, var(--nh-border));
    background: color-mix(in srgb, var(--nh-accent) 16%, transparent);
  }
  .nh-session-row.is-selected::before {
    content: '';
    position: absolute;
    inset-block: 0.3rem;
    inset-inline-start: 0.18rem;
    width: 3px;
    border-radius: 2px;
    background: var(--nh-accent);
  }
  .nh-session-row.is-pending {
    border-style: dashed;
    opacity: 0.7;
  }
  .nh-session-row:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: 1px;
  }
  .nh-session-when {
    font-size: 0.85rem;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .nh-session-meta {
    grid-column: 1 / -1;
    min-width: 0;
    overflow: hidden;
    color: var(--nh-text-muted);
    font-size: 0.72rem;
    line-height: 1.25;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .nh-session-capped {
    justify-self: end;
    align-self: center;
    font-size: 0.68rem;
  }
  .nh-session-empty {
    margin: 0;
    font-size: 0.85rem;
  }
  @media (pointer: coarse), (max-width: 899px) {
    .nh-session-row {
      min-height: 44px;
    }
  }
</style>
