<script setup lang="ts">
  import { computed, nextTick, ref, onMounted, watch } from 'vue';
  import { useRoute } from 'vue-router';
  import IntegrationPageHeader from '../shared/IntegrationPageHeader.vue';
  import IntegrationSections from '../shared/IntegrationSections.vue';
  import ConnectionFeedback from '../shared/ConnectionFeedback.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiCard from '@/components/ui/UiCard.vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import UiEmpty from '@/components/ui/UiEmpty.vue';
  import type { IconName } from '@/components/ui/icons';
  import { COMMON_HELP, matchesHelpTopic, type HelpTopic } from '@/domain/integrations/help';
  import {
    integrationTypeIcon,
    integrationTypeTitle,
    providerCredentialLabel,
    providerRefreshLabel,
    providerRegionLabel,
  } from '@/domain/integrations/catalog';
  import { integrationHelp } from '@/integrations/registry';
  import { useProviderSections } from '@/composables/integrations/useProviderSections';
  import { useConnections } from '@/composables/useConnections';
  import '../connections.css';

  const route = useRoute();
  const sectionContext = useProviderSections();
  const { state, store, signal, perform, busy, error } = useConnections();
  const search = ref('');
  const typeId = computed(() => (typeof route.params.type === 'string' ? route.params.type : ''));
  const providerId = computed(() => (typeof route.params.provider === 'string' ? route.params.provider : ''));
  const providerKey = computed(() => `${typeId.value}/${providerId.value}`);
  const catalog = computed(() => state.value.catalog);
  const provider = computed(() => catalog.value?.providers.find((item) => item.key === providerKey.value) ?? null);
  const typeTitle = computed(() => integrationTypeTitle(typeId.value, catalog.value));
  const providerName = computed(() => provider.value?.name ?? providerId.value);
  const headerSubtitle = computed(() =>
    [typeTitle.value, providerName.value, 'shared guidance'].join(' · ')
  );
  const providerFacts = computed(() => {
    if (!provider.value) return [];
    return [
      providerRegionLabel(provider.value),
      providerCredentialLabel(provider.value),
      providerRefreshLabel(provider.value),
    ].filter((fact): fact is string => Boolean(fact));
  });
  const providerTopics = computed(() =>
    integrationHelp(typeId.value, providerId.value).filter((topic) =>
      matchesHelpTopic(topic, search.value)
    )
  );
  const commonTopics = computed(() =>
    COMMON_HELP.filter((topic) => matchesHelpTopic(topic, search.value))
  );
  const topicCount = computed(() => providerTopics.value.length + commonTopics.value.length);
  const hasSearch = computed(() => search.value.trim().length > 0);
  const countLabel = computed(() =>
    hasSearch.value
      ? `${topicCount.value} matching ${topicCount.value === 1 ? 'topic' : 'topics'}`
      : `${topicCount.value} ${topicCount.value === 1 ? 'topic' : 'topics'}`
  );

  const TOPIC_ICONS: Readonly<Record<string, IconName>> = {
    start: 'add',
    files: 'lock',
    values: 'tune',
    steps: 'signal',
    fields: 'link',
    repair: 'refresh',
    errors: 'warn',
    'weather-setup': 'weatherSun',
    'weather-alerts-setup': 'warn',
    'air-quality-setup': 'weatherAir',
    'fuel-prices-setup': 'fuel',
    'waste-collection-setup': 'schedule',
    'observation-sensor': 'signal',
    'observation-numbers': 'chart',
    'observation-off': 'disabled',
  };
  function topicIcon(topic: HelpTopic): IconName {
    return TOPIC_ICONS[topic.id] ?? 'help';
  }
  function clearSearch() {
    search.value = '';
  }
  function focusHash() {
    if (!route.hash) return;
    void nextTick(() => {
      const topic = document.getElementById(route.hash.slice(1));
      topic?.focus({ preventScroll: true });
      topic?.scrollIntoView({ block: 'start' });
    });
  }
  onMounted(async () => {
    focusHash();
    // Direct help bookmarks have no board load, so fetch provider context metadata once.
    if (state.value.catalog) return;
    await perform(() => store.dispatch('integrations/loadCatalog', signal));
  });
  watch(() => route.hash, focusHash);
</script>
<template>
  <div class="connections connection-stack connection-help-page">
    <IntegrationPageHeader
      title="Integrations help"
      :subtitle="headerSubtitle"
      icon="help" />
    <IntegrationSections active="help" :context="sectionContext" />
    <ConnectionFeedback :error="error" :busy="busy" compact-busy />

    <div class="help-layout">
      <aside class="help-side">
        <UiCard
          :title="providerName"
          :icon="integrationTypeIcon(typeId)"
          :heading-level="2"
          class="help-provider-card">
          <p class="help-provider-type">{{ typeTitle }}</p>
          <p class="help-provider-note">
            Provider-specific setup notes and shared guidance for this integration.
          </p>
          <div v-if="providerFacts.length" class="help-facts">
            <UiChip v-for="fact in providerFacts" :key="fact">{{ fact }}</UiChip>
          </div>
        </UiCard>
        <nav v-if="topicCount" class="help-toc" aria-label="Help topics">
          <p class="help-toc-title">On this page</p>
          <a v-for="topic in providerTopics" :key="topic.id" :href="`#${topic.id}`">
            <UiIcon :name="topicIcon(topic)" />
            {{ topic.title }}
          </a>
          <a v-for="topic in commonTopics" :key="topic.id" :href="`#${topic.id}`">
            <UiIcon :name="topicIcon(topic)" />
            {{ topic.title }}
          </a>
        </nav>
      </aside>

      <div class="help-content">
        <div class="help-search-row">
          <label class="connection-field help-search">
            <span>Find help</span>
            <input
              v-model="search"
              type="search"
              placeholder="For example: change URL or field mapping"
              autocomplete="off" />
          </label>
          <span class="help-count" aria-live="polite">{{ countLabel }}</span>
          <UiButton v-if="hasSearch && topicCount" variant="ghost" size="sm" @click="clearSearch">Clear search</UiButton>
        </div>

        <section v-if="providerTopics.length" class="help-section" aria-label="Provider guidance">
          <div class="help-section-head">
            <h2>{{ providerName }} notes</h2>
            <span>Provider-specific guidance</span>
          </div>
          <UiCard
            v-for="topic in providerTopics"
            :id="topic.id"
            :key="topic.id"
            tabindex="-1"
            :title="topic.title"
            :icon="topicIcon(topic)"
            :heading-level="3"
            class="connection-help-topic help-topic is-provider-topic">
            <template #tools><UiChip tone="info">For your provider</UiChip></template>
            <p v-for="paragraph in topic.paragraphs" :key="paragraph">{{ paragraph }}</p>
          </UiCard>
        </section>

        <section v-if="commonTopics.length" class="help-section" aria-label="Shared guidance">
          <div class="help-section-head">
            <h2>Shared guidance</h2>
            <span>Applies to every integration</span>
          </div>
          <UiCard
            v-for="topic in commonTopics"
            :id="topic.id"
            :key="topic.id"
            tabindex="-1"
            :title="topic.title"
            :icon="topicIcon(topic)"
            :heading-level="3"
            class="connection-help-topic help-topic">
            <p v-for="paragraph in topic.paragraphs" :key="paragraph">{{ paragraph }}</p>
          </UiCard>
        </section>

        <UiEmpty
          v-if="!topicCount"
          icon="search"
          title="No matching topics"
          text="Try a shorter or different search term. Shared guidance covers setup, saved files, request values and errors.">
          <UiButton @click="clearSearch">Clear search</UiButton>
        </UiEmpty>
      </div>
    </div>
  </div>
</template>

<style scoped>
  .connection-help-page {
    min-width: 0;
  }
  .help-layout {
    display: grid;
    grid-template-columns: 14rem minmax(0, 1fr);
    gap: var(--nh-space);
    align-items: start;
    min-width: 0;
  }
  .help-side {
    position: sticky;
    top: calc(var(--nh-header-h) + var(--nh-space));
    display: grid;
    gap: var(--nh-gap);
    min-width: 0;
  }
  .help-provider-card {
    margin: 0;
  }
  .help-provider-type {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.75rem;
    font-weight: 650;
    letter-spacing: 0.04em;
    text-transform: uppercase;
  }
  .help-provider-note {
    margin: 0.45rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
    line-height: 1.45;
  }
  .help-facts {
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    margin-top: 0.65rem;
    min-width: 0;
  }
  .help-facts :deep(.nh-chip) {
    max-width: 100%;
    height: auto;
    padding: 0.2rem 0.55rem;
    white-space: normal;
    line-height: 1.3;
    overflow-wrap: anywhere;
  }
  .help-toc {
    display: grid;
    gap: 0.1rem;
    padding: 0.5rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-l);
    background: var(--nh-surface);
  }
  .help-toc-title {
    margin: 0 0 0.25rem;
    padding: 0.25rem 0.5rem;
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    font-weight: 700;
    letter-spacing: 0.06em;
    text-transform: uppercase;
  }
  .help-toc a {
    display: flex;
    align-items: center;
    gap: 0.45rem;
    min-height: var(--nh-touch-h);
    padding: 0.25rem 0.5rem;
    border-radius: var(--nh-radius-s);
    color: var(--nh-text-muted);
    font-size: 0.8rem;
    font-weight: 500;
    text-decoration: none;
    line-height: 1.3;
  }
  .help-toc a:hover {
    background: var(--nh-surface-2);
    color: var(--nh-text);
  }
  .help-toc a .nh-ic {
    width: 0.95rem;
    height: 0.95rem;
    color: var(--nh-accent);
  }
  .help-content {
    display: grid;
    gap: var(--nh-space);
    min-width: 0;
  }
  .help-search-row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.6rem 0.9rem;
  }
  .help-search {
    flex: 1 1 18rem;
    gap: 0.35rem;
  }
  .help-search > span {
    color: var(--nh-text-muted);
    font-size: 0.78rem;
    font-weight: 600;
  }
  .help-count {
    align-self: center;
    color: var(--nh-text-muted);
    font-size: 0.8rem;
  }
  .help-section {
    display: grid;
    gap: var(--nh-gap);
    min-width: 0;
  }
  .help-section-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: 0.35rem 0.75rem;
  }
  .help-section-head h2 {
    margin: 0;
    font-size: 1rem;
    font-weight: 650;
  }
  .help-section-head span {
    color: var(--nh-text-muted);
    font-size: 0.78rem;
  }
  .help-topic {
    margin: 0;
    scroll-margin-top: calc(var(--nh-header-h) + var(--nh-space));
  }
  .help-topic.is-provider-topic {
    border-color: color-mix(in srgb, var(--nh-accent) 32%, var(--nh-border));
  }
  .help-topic :deep(p) {
    margin: 0;
    color: var(--nh-text);
    font-size: 0.9rem;
    line-height: 1.55;
  }
  .help-topic :deep(p + p) {
    margin-top: 0.55rem;
  }
  .help-topic:focus-visible {
    outline: 3px solid var(--nh-focus);
    outline-offset: 2px;
  }
  @media (max-width: 760px) {
    .help-layout {
      grid-template-columns: minmax(0, 1fr);
    }
    .help-side {
      position: static;
    }
    .help-toc {
      grid-template-columns: repeat(2, minmax(0, 1fr));
    }
    .help-toc-title {
      grid-column: 1 / -1;
    }
  }
  @media (max-width: 460px) {
    .help-toc {
      grid-template-columns: minmax(0, 1fr);
    }
  }
</style>
