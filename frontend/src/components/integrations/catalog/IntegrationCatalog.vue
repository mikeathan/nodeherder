<script setup lang="ts">
  import { computed, ref, watch } from 'vue';
  import type { RouteLocationRaw } from 'vue-router';
  import type { ConnectionCatalog } from '@/types/integrations';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import IntegrationTypeCard from './IntegrationTypeCard.vue';
  import {
    integrationTypeIcon,
    integrationTypeProviders,
    integrationTypeTitle,
    matchesCatalogQuery,
    providerCredentialLabel,
    providerRegionLabel,
    providerRefreshLabel,
    providerIsLocal,
  } from '@/domain/integrations/catalog';

  const props = defineProps<{
    catalog: ConnectionCatalog | null;
    selectedType: string;
    busy: boolean;
    providerRoute: (key: string) => RouteLocationRaw;
  }>();
  const emit = defineEmits<{ add: [key: string]; select: [typeId: string]; back: [] }>();
  const query = ref('');
  const types = computed(() => {
    const catalog = props.catalog;
    return (catalog?.types ?? []).filter((type) =>
      matchesCatalogQuery(
        query.value,
        type.name,
        type.description,
        ...integrationTypeProviders(catalog, type.id).map((provider) => provider.name)
      )
    );
  });
  const activeTypeName = computed(() =>
    props.selectedType ? integrationTypeTitle(props.selectedType, props.catalog) : ''
  );
  const providers = computed(() => {
    if (!props.selectedType) return [];
    return integrationTypeProviders(props.catalog, props.selectedType).filter((provider) =>
      matchesCatalogQuery(
        query.value,
        provider.name,
        providerRegionLabel(provider),
        providerCredentialLabel(provider),
        providerRefreshLabel(provider),
        provider.origin ?? ''
      )
    );
  });
  watch(
    () => props.selectedType,
    () => {
      query.value = '';
    }
  );
  watch(
    () => props.catalog,
    (catalog) => {
      if (props.selectedType && !catalog?.types.some((type) => type.id === props.selectedType)) emit('back');
    }
  );
  function providerCount(typeId: string): number {
    return integrationTypeProviders(props.catalog, typeId).length;
  }
  function clearQuery() {
    query.value = '';
  }
</script>

<template>
  <div class="integration-catalog">
    <template v-if="!selectedType">
      <p class="catalog-step">Step 1 of 2 · choose an integration type. Providers are chosen next.</p>
      <label class="catalog-search">
        <span>Search integration types and providers</span>
        <input v-model="query" type="search" placeholder="Search types or providers" autocomplete="off" />
      </label>

      <section class="catalog-types" aria-label="Integration types">
        <IntegrationTypeCard
          v-for="type in types"
          :key="type.id"
          :type="type"
          :provider-count="providerCount(type.id)"
          @select="emit('select', type.id)" />
      </section>

      <p v-if="catalog?.available && !types.length" class="catalog-muted">
        {{ query ? 'No integrations match this search.' : 'No integration types are installed.' }}
        <UiButton v-if="query" variant="ghost" size="sm" @click="clearQuery">Clear search</UiButton>
      </p>
      <p v-if="catalog?.available && !catalog.providers.length" class="catalog-muted">
        No provider definitions are installed. Add provider files, then reload.
      </p>
    </template>

    <section v-else class="catalog-providers" :aria-label="activeTypeName">
      <p class="catalog-step">Step 2 of 2 · provider details stay visible before setup starts.</p>
      <label class="catalog-search">
        <span>Search providers</span>
        <input v-model="query" type="search" placeholder="Search providers" autocomplete="off" />
      </label>

      <p v-if="!providers.length && query.trim()" class="catalog-muted">
        No providers match this search.
        <UiButton variant="ghost" size="sm" @click="clearQuery">Clear search</UiButton>
      </p>
      <p v-else-if="!providers.length" class="catalog-muted">
        No provider is configured for this integration type. Add a provider definition before setting it up.
      </p>
      <p v-else-if="providers.length > 1" class="catalog-muted">
        Choose the provider for your region or data source. Coverage is shown where it is limited.
      </p>

      <div class="catalog-provider-list">
        <div v-for="provider in providers" :key="provider.key" class="catalog-provider-row">
          <span class="catalog-provider-icon"><UiIcon :name="integrationTypeIcon(selectedType)" /></span>
          <div class="catalog-provider-copy">
            <div class="catalog-provider-heading">
              <h3>{{ provider.name }}</h3>
              <span v-if="providerRegionLabel(provider)" class="catalog-provider-region">
                {{ providerRegionLabel(provider) }}
              </span>
            </div>
            <p v-if="provider.disk_error" role="status">{{ provider.disk_error }}</p>
            <p>
              {{ providerCredentialLabel(provider) }} · {{ providerRefreshLabel(provider)
              }}<span v-if="provider.origin && !providerIsLocal(provider)"> · {{ provider.origin }}</span>
            </p>
          </div>
          <div class="catalog-provider-actions">
            <UiButton
              variant="primary"
              :disabled="busy || !provider.available"
              @click="emit('add', provider.key)"
              >{{ provider.available ? 'Set up' : 'Unavailable' }}</UiButton
            >
            <UiButton v-if="!providerIsLocal(provider)" :to="providerRoute(provider.key)" :disabled="busy"
              >Configure operations</UiButton
            >
          </div>
        </div>
      </div>
    </section>
  </div>
</template>

<style scoped>
  .integration-catalog {
    display: grid;
    gap: 1rem;
    min-width: 0;
  }
  .catalog-step {
    color: var(--nh-text-muted);
    font-size: 0.8rem;
    margin: 0;
  }
  .catalog-search {
    display: grid;
    gap: 0.4rem;
    font-weight: 600;
  }
  .catalog-search input {
    box-sizing: border-box;
    width: 100%;
    min-height: 44px;
    padding: 0.6rem 0.75rem;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
    color: var(--nh-text);
    font: inherit;
  }
  .catalog-types {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 18rem), 1fr));
    gap: 0.75rem;
  }
  .integration-catalog h3 {
    margin: 0;
    font-size: 0.95rem;
    overflow-wrap: anywhere;
  }
  .catalog-provider-heading {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.45rem;
  }
  .catalog-provider-region {
    padding: 0.12rem 0.45rem;
    border-radius: 999px;
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
    font-size: 0.68rem;
    white-space: nowrap;
  }
  .integration-catalog p {
    margin: 0.3rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
    overflow-wrap: anywhere;
  }
  .catalog-provider-list {
    display: grid;
    gap: 0.5rem;
  }
  .catalog-provider-row {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.75rem;
    padding: 0.85rem 0;
    border-top: var(--nh-border-w) solid var(--nh-border);
  }
  .catalog-provider-list .catalog-provider-row:first-child {
    border-top: 0;
  }
  .catalog-provider-copy {
    flex: 1;
    min-width: 7rem;
  }
  .catalog-provider-icon {
    display: grid;
    place-items: center;
    flex: none;
    width: 2.2rem;
    height: 2.2rem;
    border-radius: 50%;
    background: var(--nh-surface-2);
    color: var(--nh-accent);
  }
  .catalog-provider-icon :deep(.nh-ic) {
    width: 1.15rem;
    height: 1.15rem;
  }
  .catalog-provider-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .catalog-muted {
    color: var(--nh-text-muted);
  }
  .catalog-muted .nh-btn {
    margin-inline-start: 0.4rem;
  }
</style>
