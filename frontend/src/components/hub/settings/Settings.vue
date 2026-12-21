<script setup lang="ts">
  /*
   * Settings host (spec 007 US-05, spec 059 FR-01). Sections come from the registry so ids
   * never depend on display titles. The open section is kept in the URL (?section=) and
   * the first section keeps a clean URL.
   */
  import { computed } from 'vue';
  import { useRoute, useRouter } from 'vue-router';
  import {
    SETTINGS_SECTIONS,
    groupSettingsSections,
    resolveSettingsSection,
    sectionQueryValue,
  } from './sections';
  import UiPageHeader from '@/components/ui/UiPageHeader.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import { useThemeSettings } from '@/composables/useThemeSettings';
  import { store } from '@/store';
  import type { SettingsSectionId } from './sections';

  const route = useRoute();
  const router = useRouter();

  const groups = groupSettingsSections();
  const { mode, settings: theme } = useThemeSettings();
  const healthLabels = { ok: 'Healthy', degraded: 'Degraded', unknown: 'Unknown' } as const;

  /** One-line live summary under a rail label; cheap reads only, no transport calls. */
  function summary(id: SettingsSectionId): string {
    switch (id) {
      case 'appearance':
        return `${theme.value.theme} · ${mode.value} · ${theme.value.fontScale}%`;
      case 'cleanup': {
        const unread = store.getters['notifications/unreadCount']() as number;
        const logs = (store.getters['console/messages']() as unknown[]).length;
        return `${unread} unread · ${logs} logs`;
      }
      case 'general': {
        const zone = store.getters['hub/timezone'] as string;
        const baseTopic = store.getters['hub/mqttBaseTopic'] as string;
        return `${zone || 'Browser zone'} · ${baseTopic}`;
      }
      case 'device-defaults': {
        const defaults = store.getters['hub/deviceDefaults']();
        return defaults ? `${defaults.metricsEnabled ? 'history on' : 'history off'}` : 'Not loaded';
      }
      case 'system': {
        const health = store.getters['hub/systemHealth']() as { status: keyof typeof healthLabels } | null;
        return health ? healthLabels[health.status] ?? health.status : 'Not loaded';
      }
      case 'storage': {
        const history = store.getters['hub/history']();
        return history ? `Keep ${history.expireAt.value} ${history.expireAt.unit}` : 'Not loaded';
      }
      case 'logger': {
        const logger = store.getters['hub/logger']();
        return logger ? `${logger.level} · ${logger.enableRemoteLogger ? 'streaming' : 'paused'}` : 'Not loaded';
      }
      case 'mcp': {
        const status = store.getters['hub/mcpStatus']();
        return status?.running ? `Running · ${status.connectedClients ?? 0} clients` : 'Stopped';
      }
      case 'assistant':
        return store.getters['hub/assistant']()?.url ? 'Address set' : 'Not configured';
      default:
        return '';
    }
  }
  const current = computed(() => resolveSettingsSection(route.query.section));

  function select(id: string) {
    const section = SETTINGS_SECTIONS.find((candidate) => candidate.id === id);
    if (!section || section.id === current.value.id) return;
    router.replace({ query: { ...route.query, section: sectionQueryValue(section) } });
  }
</script>

<template>
  <div>
    <UiPageHeader title="Settings" subtitle="Hub behaviour for this home, plus appearance for this browser." />
    <div class="nh-settings">
      <nav class="nh-vtabs" aria-label="Settings sections">
        <div v-for="group in groups" :key="group.group" class="nh-vgroup">
          <p :id="`settings-group-${group.group}`" class="nh-vgroup-label">{{ group.label }}</p>
          <ul :aria-labelledby="`settings-group-${group.group}`">
            <li v-for="section in group.sections" :key="section.id">
              <a
                href="#"
                class="nh-vtab"
                :aria-current="current.id === section.id ? 'page' : undefined"
                @click.prevent="select(section.id)">
                <UiIcon :name="section.icon" />
                <span class="nh-vtab-text">
                  <b>{{ section.title }}</b>
                  <small>{{ summary(section.id) }}</small>
                </span>
              </a>
            </li>
          </ul>
        </div>
      </nav>

      <div class="nh-settings-body" :class="{ 'is-wide': current.id === 'zigbee-network' }">
        <component :is="current.content" :key="current.id" />
      </div>
    </div>
  </div>
</template>

<style scoped>
  .nh-settings {
    display: grid;
    grid-template-columns: 14rem minmax(0, 1fr);
    gap: calc(var(--nh-space) * 1.2);
    align-items: start;
  }
  .nh-settings-body {
    max-width: 56rem;
    min-width: 0;
  }
  /* The mesh map benefits from the full content column on desktop (spec 144). */
  .nh-settings-body.is-wide {
    max-width: none;
  }
  .nh-vtabs {
    position: sticky;
    top: calc(var(--nh-header-h) + var(--nh-space));
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }
  .nh-vgroup ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }
  .nh-vgroup-label {
    margin: 0 0 0.35rem;
    padding: 0 0.8rem;
    font-size: 0.72rem;
    font-weight: 650;
    letter-spacing: 0.06em;
    text-transform: uppercase;
    color: var(--nh-text-muted);
  }
  .nh-vtab {
    display: flex;
    align-items: center;
    gap: 0.55rem;
    padding: 0.55rem 0.8rem;
    border-radius: var(--nh-radius-m);
    text-decoration: none;
    color: var(--nh-text-muted);
    font-weight: 500;
  }
  .nh-vtab .nh-ic {
    width: 1.05rem;
    height: 1.05rem;
    opacity: 0.85;
  }
  .nh-vtab[aria-current='page'] .nh-ic {
    opacity: 1;
  }
  .nh-vtab-text {
    display: flex;
    flex-direction: column;
    min-width: 0;
  }
  .nh-vtab-text b {
    font-weight: inherit;
  }
  .nh-vtab-text small {
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    font-weight: 400;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .nh-vtab[aria-current='page'] .nh-vtab-text small {
    color: var(--nh-accent-strong);
  }
  .nh-vtab:hover {
    background: var(--nh-surface-2);
    color: var(--nh-text);
  }
  .nh-vtab[aria-current='page'] {
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong);
    font-weight: 650;
  }
  @media (max-width: 860px) {
    .nh-settings {
      grid-template-columns: minmax(0, 1fr);
    }
    .nh-vtabs {
      position: static;
      flex-direction: row;
      align-items: center;
      gap: 0.75rem;
      overflow-x: auto;
      padding-bottom: 0.35rem;
      scrollbar-width: none;
    }
    .nh-vgroup {
      display: flex;
      align-items: center;
      gap: 0.4rem;
    }
    .nh-vgroup-label {
      margin: 0;
      padding: 0;
      white-space: nowrap;
    }
    .nh-vgroup ul {
      flex-direction: row;
      gap: 0.15rem;
    }
    .nh-vtab {
      white-space: nowrap;
    }
  }
</style>
