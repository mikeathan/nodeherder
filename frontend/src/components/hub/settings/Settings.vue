<script setup lang="ts">
  /*
   * Settings host (spec 007 US-05, spec 059 FR-01, spec 145). Categories and section
   * tabs come from the registry so ids never depend on display titles. The open section
   * stays in the URL (?section=) and the first section keeps a clean URL.
   */
  import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue';
  import { useRoute, useRouter } from 'vue-router';
  import {
    SETTINGS_SECTIONS,
    groupSettingsSections,
    resolveSettingsSection,
    sectionQueryValue,
  } from './sections';
  import UiPageHeader from '@/components/ui/UiPageHeader.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import type { SettingsSection } from './sections';

  const route = useRoute();
  const router = useRouter();
  const categoriesEl = ref<HTMLElement | null>(null);
  const tabsEl = ref<HTMLElement | null>(null);

  const groups = groupSettingsSections();
  const current = computed(() => resolveSettingsSection(route.query.section));
  const currentGroup = computed(
    () => groups.find((group) => group.sections.some((section) => section.id === current.value.id)) ?? groups[0]
  );

  /** Resolve a section's route link; the unused section query falls back to a clean URL. */
  function sectionHref(section: SettingsSection): string {
    const query = sectionQueryValue(section);
    return router.resolve({ path: '/settings', query: query ? { section: query } : {} }).href;
  }

  /** Category link target: the category's first section, or the section query when needed. */
  function groupHref(group: (typeof groups)[number]): string {
    const first = group.sections[0];
    return first ? sectionHref(first) : '/settings';
  }

  /** Switch sections with replace so Back leaves Settings instead of stepping through tabs. */
  function select(id: string) {
    const section = SETTINGS_SECTIONS.find((candidate) => candidate.id === id);
    if (!section || section.id === current.value.id) return;
    router.replace({ query: { ...route.query, section: sectionQueryValue(section) } });
  }

  function selectGroup(group: (typeof groups)[number]) {
    if (group.group === currentGroup.value.group) return;
    const first = group.sections[0];
    if (first) select(first.id);
  }

  /** Keep the active link visible inside its horizontal scroller on small screens. */
  function revealActive(container: HTMLElement | null, selector: string) {
    if (!container) return;
    const active = container.querySelector<HTMLElement>(selector);
    if (!active) return;
    const edge = 8;
    const bounds = container.getBoundingClientRect();
    const item = active.getBoundingClientRect();
    if (item.left < bounds.left + edge) container.scrollLeft -= bounds.left + edge - item.left;
    else if (item.right > bounds.right - edge) container.scrollLeft += item.right - (bounds.right - edge);
  }

  function revealActiveLinks() {
    revealActive(categoriesEl.value, '[aria-current="true"]');
    revealActive(tabsEl.value, '[aria-current="page"]');
  }

  watch(
    () => current.value.id,
    async () => {
      await nextTick();
      revealActiveLinks();
    }
  );
  onMounted(() => {
    revealActiveLinks();
    window.addEventListener('resize', revealActiveLinks);
  });
  onBeforeUnmount(() => window.removeEventListener('resize', revealActiveLinks));
</script>

<template>
  <div>
    <UiPageHeader title="Settings" subtitle="Hub behaviour for this home, plus appearance for this browser." />
    <div class="nh-settings">
      <nav ref="categoriesEl" class="nh-settings-cats" aria-label="Settings categories">
        <ul>
          <li v-for="group in groups" :key="group.group">
            <a
              :href="groupHref(group)"
              class="nh-settings-cat"
              :aria-current="currentGroup.group === group.group ? 'true' : undefined"
              @click.prevent="selectGroup(group)">
              {{ group.label }}
            </a>
          </li>
        </ul>
      </nav>

      <div class="nh-settings-main">
        <nav ref="tabsEl" class="nh-settings-tabs" :aria-label="`${currentGroup.label} settings`">
          <ul>
            <li v-for="section in currentGroup.sections" :key="section.id">
              <a
                :href="sectionHref(section)"
                class="nh-settings-tab"
                :aria-current="current.id === section.id ? 'page' : undefined"
                @click.prevent="select(section.id)">
                <UiIcon :name="section.icon" />
                <span>{{ section.title }}</span>
              </a>
            </li>
          </ul>
        </nav>

        <div class="nh-settings-body" :class="{ 'is-wide': current.id === 'zigbee-network' || current.id === 'firmware' }">
          <component :is="current.content" :key="current.id" />
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
  .nh-settings {
    display: grid;
    grid-template-columns: 12rem minmax(0, 1fr);
    gap: calc(var(--nh-space) * 1.2);
    align-items: start;
  }
  .nh-settings-main {
    min-width: 0;
  }
  .nh-settings-body {
    max-width: 56rem;
    min-width: 0;
  }
  /* The mesh map benefits from the full content column on desktop (spec 144). */
  .nh-settings-body.is-wide {
    max-width: none;
  }
  .nh-settings-cats {
    position: sticky;
    top: calc(var(--nh-header-h) + var(--nh-space));
  }
  .nh-settings-cats ul,
  .nh-settings-tabs ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
  }
  .nh-settings-cats ul {
    flex-direction: column;
    gap: 0.15rem;
  }
  .nh-settings-cat {
    display: flex;
    align-items: center;
    min-height: 2.5rem;
    padding: 0.45rem 0.8rem;
    border-radius: var(--nh-radius-m);
    color: var(--nh-text-muted);
    font-weight: 500;
    text-decoration: none;
  }
  .nh-settings-cat:hover {
    background: var(--nh-surface-2);
    color: var(--nh-text);
  }
  .nh-settings-cat[aria-current='true'] {
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong);
    font-weight: 650;
  }
  .nh-settings-cat:focus-visible,
  .nh-settings-tab:focus-visible {
    outline-offset: -2px;
  }
  .nh-settings-tabs {
    margin-bottom: var(--nh-space);
    padding: 4px 4px 0;
    border-bottom: var(--nh-border-w) solid var(--nh-border-strong);
    overflow-x: auto;
    scrollbar-width: none;
  }
  .nh-settings-tabs ul {
    gap: 0.2rem;
  }
  .nh-settings-tab {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    min-height: 2.4rem;
    margin-bottom: -1px;
    padding: 0 0.8rem;
    border-bottom: 2px solid transparent;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
    font-weight: 600;
    text-decoration: none;
    white-space: nowrap;
  }
  .nh-settings-tab .nh-ic {
    width: 1rem;
    height: 1rem;
    opacity: 0.85;
  }
  .nh-settings-tab:hover {
    color: var(--nh-text);
  }
  .nh-settings-tab[aria-current='page'] {
    border-bottom-color: var(--nh-accent-strong);
    color: var(--nh-accent-strong);
    font-weight: 650;
  }
  .nh-settings-tab[aria-current='page'] .nh-ic {
    opacity: 1;
  }
  @media (max-width: 860px) {
    .nh-settings {
      grid-template-columns: minmax(0, 1fr);
      gap: 0.75rem;
    }
    .nh-settings-cats {
      position: static;
      overflow-x: auto;
      scrollbar-width: none;
      padding: 4px 4px 0.15rem;
    }
    .nh-settings-cats ul {
      flex-direction: row;
      gap: 0.25rem;
    }
    .nh-settings-cat {
      min-height: 2.75rem;
      padding: 0.45rem 0.75rem;
      white-space: nowrap;
    }
    .nh-settings-tab {
      min-height: 2.75rem;
      padding: 0 0.65rem;
    }
  }
</style>
