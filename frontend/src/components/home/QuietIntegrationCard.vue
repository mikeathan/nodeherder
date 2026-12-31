<script setup lang="ts">
  /*
   * One compact integration reading in a Quiet Grid section / Section Focus.
   *
   * Presentation only: the capability-owned `tile` view model supplies short labels and values;
   * Home owns neither transport nor saved placement. The card uses the same frame, typography,
   * semantic tones and coarse-pointer sizing as QuietReadingCard. Clicking the whole tile opens the
   * integration result; edit mode keeps the same visual but disables navigation and exposes remove.
   */
  import { computed } from 'vue';
  import type { HomeIntegrationCard } from '@/types/home';
  import type { HomeSourcePresentation } from '@/domain/home/cards';
  import type { IntegrationTileAccent, IntegrationTilePresentation } from '@/integrations/types';
  import { homeIntegrationCard } from '@/domain/home/cards';
  import { RouteName } from '@/types/router';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import type { IconName } from '@/components/ui/icons';

  const props = defineProps<{
    card: HomeIntegrationCard;
    sources: ReadonlyMap<string, HomeSourcePresentation>;
    editing?: boolean;
    busy?: boolean;
    sourceError?: string | null;
  }>();
  defineEmits<{ remove: [] }>();

  const ACCENTS: Record<IntegrationTileAccent, string> = {
    misc: 'var(--nh-kind-misc)',
    info: 'var(--nh-info)',
    air: 'var(--nh-kind-air)',
    energy: 'var(--nh-kind-energy)',
    power: 'var(--nh-kind-power)',
    temp: 'var(--nh-kind-temp)',
    humidity: 'var(--nh-kind-humidity)',
    light: 'var(--nh-kind-light)',
    ok: 'var(--nh-ok)',
    warn: 'var(--nh-warn)',
  };

  const item = computed(() => homeIntegrationCard(props.card, props.sources));
  const tile = computed<IntegrationTilePresentation>(
    () =>
      item.value.tile ?? {
        label: item.value.title,
        value: item.value.value,
        accent: 'misc',
        tone: item.value.warning ? 'warn' : 'neutral',
      }
  );
  const destination = computed(() => ({
    name: RouteName.Integration,
    params: { id: props.card.instance_id },
    hash: '#results',
    query: { returnTo: '/groupdashboard' },
  }));
  const accent = computed(() => ACCENTS[tile.value.accent ?? 'misc']);
  const tone = computed(() => {
    if (props.sourceError) return 'muted';
    return item.value.error || item.value.warning || tile.value.tone === 'warn' ? 'warn' : 'neutral';
  });
  const cueIcon = computed<IconName | null>(() => {
    if (props.sourceError) return 'offline';
    return item.value.error || item.value.warning ? 'warn' : null;
  });
  const statusText = computed(() =>
    props.sourceError ? 'Offline · showing saved information' : item.value.status
  );
  const ariaLabel = computed(() => {
    const parts = [
      tile.value.label,
      `${tile.value.value}${tile.value.unit ? ` ${tile.value.unit}` : ''}`,
      tile.value.note,
      tile.value.tag?.label,
      tile.value.foot,
      cueIcon.value ? statusText.value : null,
    ].filter((part): part is string => Boolean(part));
    return parts.join(' · ');
  });
</script>

<template>
  <article
    class="qi-card nh-tile"
    :class="[`is-tone-${tone}`, { 'has-foot': !!tile.foot, 'is-editing': editing }]"
    :style="{ '--kind': accent }"
    :data-home-card="card.id"
    :data-source-kind="item.reference.kind"
    :aria-label="ariaLabel">
    <header class="qi-head">
      <span class="qi-label">
        <RouterLink v-if="!editing" class="qi-link" :to="destination" :aria-label="ariaLabel" :title="tile.label">
          {{ tile.label }}
        </RouterLink>
        <span v-else class="qi-link is-static" :title="tile.label">{{ tile.label }}</span>
      </span>
      <span class="qi-meta">
        <span v-if="tile.tag" class="qi-tag" :class="`is-${tile.tag.tone ?? 'neutral'}`" :title="tile.tag.label">
          <span class="qi-tag-text">{{ tile.tag.label }}</span>
        </span>
        <UiIcon v-if="cueIcon" :name="cueIcon" class="qi-cue" :title="statusText" />
      </span>
    </header>

    <div class="qi-row">
      <span class="qi-icon" aria-hidden="true">
        <component v-if="item.icon" :is="item.icon.component" v-bind="item.icon.props" />
        <UiIcon v-else name="connections" />
      </span>
      <span class="qi-main nh-tile-body">
        <span class="qi-value nh-tile-value">{{ tile.value }}</span>
        <span v-if="tile.unit" class="qi-unit">{{ tile.unit }}</span>
        <span v-if="tile.note" class="qi-note">{{ tile.note }}</span>
      </span>
    </div>

    <span v-if="tile.foot" class="qi-foot" :title="tile.foot">{{ tile.foot }}</span>
    <span v-if="cueIcon" class="sr-only">{{ statusText }}</span>

    <button
      v-if="editing"
      class="qi-del"
      type="button"
      :disabled="busy"
      :aria-label="`Remove ${item.title} from Home`"
      @click.stop="$emit('remove')">
      <UiIcon name="close" />
    </button>
  </article>
</template>

<style scoped>
  .qi-card {
    --kind: var(--nh-kind-misc);
    position: relative;
    display: flex;
    flex-direction: column;
    justify-content: space-between;
    min-width: 0;
    min-height: 86px;
    inline-size: 100%;
    block-size: 100%;
    padding: 11px 12px 10px;
    border-radius: var(--nh-radius-l);
    border: var(--nh-border-w) solid transparent;
    background: var(--nh-surface);
    box-shadow: var(--nh-shadow-1);
    color: var(--nh-text);
  }
  [data-mode='dark'] .qi-card { border-color: var(--nh-border); }
  .qi-card.is-tone-warn {
    border-color: color-mix(in srgb, var(--nh-warn) 34%, var(--nh-border));
    background: color-mix(in srgb, var(--nh-warn) 5%, var(--nh-surface));
  }
  [data-mode='dark'] .qi-card.is-tone-warn { border-color: color-mix(in srgb, var(--nh-warn) 34%, var(--nh-border)); }
  .qi-card.is-tone-muted {
    background: color-mix(in srgb, var(--nh-warn) 4%, var(--nh-surface));
    color: var(--nh-text-muted);
  }
  .qi-card.has-foot { padding-top: 9px; padding-bottom: 8px; }

  .qi-head {
    display: flex;
    align-items: center;
    gap: 5px;
    min-width: 0;
    min-height: 18px;
    margin-bottom: 6px;
    flex: none;
  }
  .qi-label {
    display: inline-flex;
    align-items: center;
    flex: 0 1 auto;
    min-width: 0;
    color: var(--nh-text-muted);
    font-size: 0.6rem;
    font-weight: 700;
    letter-spacing: 0.075em;
    line-height: 1.1;
    text-transform: uppercase;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .qi-link {
    color: inherit;
    text-decoration: none;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .qi-link::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: var(--nh-radius-l);
  }
  .qi-link:focus-visible { outline: none; }
  .qi-link:focus-visible::after {
    outline: 3px solid var(--nh-accent);
    outline-offset: -3px;
  }
  .qi-link.is-static::after { content: none; }
  .qi-meta {
    margin-left: auto;
    display: inline-flex;
    align-items: center;
    gap: 4px;
    flex: 0 1 auto;
    min-width: 0;
    max-width: 65%;
  }
  .qi-tag {
    display: inline-flex;
    align-items: center;
    flex: 0 1 auto;
    min-width: 0;
    max-width: 7.5rem;
    height: 18px;
    padding: 0 5px;
    border-radius: var(--nh-radius-s);
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    font-size: 0.58rem;
    font-weight: 650;
    letter-spacing: 0.01em;
    line-height: 1;
    white-space: nowrap;
  }
  .qi-tag-text {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .qi-tag.is-ok { background: var(--nh-ok-soft); color: var(--nh-ok-strong); }
  .qi-tag.is-warn { background: var(--nh-warn-soft); color: var(--nh-warn-strong); }
  .qi-tag.is-info { background: var(--nh-info-soft); color: var(--nh-info-strong); }
  .qi-tag.is-accent { background: var(--nh-accent-soft); color: var(--nh-accent-strong); }
  .qi-cue {
    width: 0.72rem;
    height: 0.72rem;
    flex: none;
    color: var(--nh-warn-strong);
  }

  .qi-row {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    min-width: 0;
    margin-top: auto;
  }
  .qi-icon {
    display: inline-grid;
    place-items: center;
    width: 1.75rem;
    height: 1.75rem;
    border-radius: 50%;
    flex: none;
    background: var(--nh-surface-2);
    color: color-mix(in srgb, var(--kind) 80%, var(--nh-text));
    overflow: hidden;
  }
  .qi-icon :deep(.nh-ic) { width: 1.05rem; height: 1.05rem; }
  .qi-icon :deep(svg) { width: 1.1rem; height: 1.1rem; }
  .qi-main {
    display: inline-flex;
    align-items: flex-end;
    min-width: 0;
    overflow: hidden;
    line-height: 1;
  }
  .qi-value {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--nh-text);
    font-family: var(--nh-font-display);
    font-size: 1.4rem;
    font-weight: 650;
    letter-spacing: -0.025em;
    line-height: 1.05;
    font-variant-numeric: tabular-nums;
  }
  .qi-card.is-tone-muted .qi-value { color: var(--nh-text-muted); }
  .qi-unit {
    margin-bottom: 2px;
    margin-left: 3px;
    flex: none;
    color: var(--nh-text-muted);
    font-size: 0.66rem;
    font-weight: 600;
    line-height: 1;
    white-space: nowrap;
  }
  .qi-note {
    margin-bottom: 2px;
    margin-left: 4px;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--nh-text);
    font-size: 0.68rem;
    font-weight: 600;
    line-height: 1;
  }
  .qi-foot {
    display: block;
    margin-top: 4px;
    overflow: hidden;
    color: var(--nh-text-muted);
    font-size: 0.6rem;
    font-weight: 500;
    line-height: 1.15;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: none;
  }
  .qi-del {
    position: absolute;
    top: -0.5rem;
    right: -0.5rem;
    z-index: 2;
    width: 1.75rem;
    height: 1.75rem;
    padding: 0;
    display: grid;
    place-items: center;
    border: 2px solid var(--nh-surface);
    border-radius: 50%;
    background: var(--nh-danger);
    color: white;
    cursor: pointer;
  }
  .qi-del:focus-visible { outline: 2px solid var(--nh-accent); outline-offset: 2px; }
  .qi-del :deep(.nh-ic) { width: 0.9rem; height: 0.9rem; }

  @media (pointer: coarse) {
    .qi-card { padding-left: 0.95rem; padding-right: 0.95rem; padding-bottom: 0.85rem; min-height: 92px; }
    .qi-del::after { content: ''; position: absolute; inset: -8px; }
  }
</style>
