<script setup lang="ts">
  /* Main navigation. A fixed column on wide screens, a drawer below 960px. */
  import { useRoute } from 'vue-router';
  import { RouteName } from '@/types/router';
  import { useSession } from '@/composables/useSession';
  import { useGlobalSearchPanel } from '@/composables/useGlobalSearchPanel';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import AppLogo from '@/components/ui/AppLogo.vue';
  import { availableNavItems, isNavActive, NAV_ITEMS } from './navigation';

  defineEmits<{ (e: 'navigate'): void; (e: 'collapse'): void }>();

  const route = useRoute();
  // Wireless observation is no longer a nav item: it is an integration, reached from its catalog
  // card or a Home shortcut. The route survives, so those entry points and deep links still work.
  const navItems = () => availableNavItems(NAV_ITEMS);
  const { signOut } = useSession();
  const { show: showSearch } = useGlobalSearchPanel();
  const version = __APP_VERSION__;
</script>

<template>
  <nav class="nh-nav" aria-label="Main">
    <div class="nh-nav-head">
      <RouterLink :to="{ name: RouteName.GroupDashboard }" class="nh-brand" @click="$emit('navigate')">
        <AppLogo :size="42" :version="version" />
      </RouterLink>
      <button type="button" class="nh-nav-collapse" aria-label="Collapse navigation" @click="$emit('collapse')">
        <UiIcon name="chevronLeft" />
      </button>
    </div>
    <!-- Keep the drawer open behind the dialog so closing search returns focus here. -->
    <button type="button" class="nh-nav-item nh-nav-search" @click="showSearch">
      <UiIcon name="search" /><span>Search</span>
    </button>
    <ul class="nh-nav-list">
      <li v-for="item in navItems()" :key="item.route">
        <RouterLink
          :to="{ name: item.route }"
          class="nh-nav-item"
          :class="{ 'is-active': isNavActive(item, route.name) }"
          :aria-current="isNavActive(item, route.name) ? 'page' : undefined"
          @click="$emit('navigate')">
          <UiIcon :name="item.icon" />
          <span>{{ item.label }}</span>
        </RouterLink>
      </li>
    </ul>
    <div class="nh-nav-foot">
      <button type="button" class="nh-nav-item" @click="signOut">
        <UiIcon name="signOut" /><span>Sign out</span>
      </button>
    </div>
  </nav>
</template>

<style scoped>
  .nh-nav {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    height: 100%;
    background: var(--nh-nav-bg, var(--nh-surface));
    border-right: var(--nh-border-w) solid var(--nh-border);
    padding: 0.75rem 0.6rem;
    padding-bottom: max(0.75rem, var(--nh-safe-bottom));
    overflow-y: auto;
  }
  .nh-nav-head {
    display: flex;
    align-items: center;
    gap: 0.25rem;
    padding: 0.2rem 0.15rem 0.9rem 0.5rem;
  }
  .nh-brand {
    display: flex;
    align-items: center;
    flex: 1;
    min-width: 0;
    padding: 0;
    text-decoration: none;
    border-radius: var(--nh-radius-m);
  }
  .nh-nav-collapse {
    display: inline-grid;
    place-items: center;
    width: 2rem;
    height: 2rem;
    flex: none;
    padding: 0;
    border: 0;
    border-radius: var(--nh-radius-s);
    background: transparent;
    color: var(--nh-text-muted);
    cursor: pointer;
  }
  .nh-nav-collapse:hover { background: var(--nh-surface-2); color: var(--nh-text); }
  .nh-nav-collapse :deep(.nh-ic) { width: 1rem; height: 1rem; }
  .nh-nav-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
  }
  .nh-nav-foot {
    margin-top: auto;
    display: flex;
    flex-direction: column;
    gap: 0.15rem;
    padding-top: 0.75rem;
    border-top: var(--nh-border-w) solid var(--nh-border);
  }
  .nh-nav-item {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0 0.7rem;
    min-height: var(--nh-ctl-h);
    border-radius: var(--nh-radius-m);
    text-decoration: none;
    color: inherit;
    background: none;
    border: 0;
    cursor: pointer;
    text-align: left;
    width: 100%;
    font-weight: 500;
    transition: background var(--nh-motion);
  }
  .nh-nav-item:hover {
    background: var(--nh-surface-2);
  }
  .nh-nav-item.is-active {
    background: var(--nh-accent-soft);
    color: var(--nh-accent-strong);
    font-weight: 650;
  }
  .nh-nav-item.is-on {
    color: var(--nh-accent-strong);
  }
  .nh-nav-search {
    display: none;
  }
  @media (pointer: coarse) {
    .nh-nav-collapse { width: var(--nh-touch-h); height: var(--nh-touch-h); }
  }
  @media (max-width: 960px) {
    .nh-nav-item { min-height: max(44px, var(--nh-ctl-h)); }
    .nh-nav-collapse { display: none; }
    .nh-nav-search { display: flex; }
  }
</style>
