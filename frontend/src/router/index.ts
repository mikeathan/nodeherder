import { createRouter, createWebHistory } from 'vue-router';
import type { RouteRecordRaw } from 'vue-router';
import LoginPage from '@/components/auth/LoginPage.vue';
import { store } from '@/store/index.js';
import { useDefaultView } from '@/composables/useDefaultView';
import { postLoginTarget } from '@/domain/default-view';
import { RouteName } from '@/types/router';

declare module 'vue-router' {
  interface RouteMeta {
    /** Header and document title. */
    title?: string;
    public?: boolean;
    requiresAuth?: boolean;
    /** 'panel' renders the route full screen without the app shell (panel mode). */
    layout?: 'app' | 'panel';
  }
}

/* Paths are unchanged from the previous UI so bookmarks keep working; screens load on demand. */
const routes: RouteRecordRaw[] = [
  { path: '/', name: RouteName.Login, component: LoginPage, meta: { title: 'Sign in', public: true } },
  {
    path: '/overview',
    redirect: (to) => ({ name: RouteName.GroupDashboard, query: { ...to.query, lens: 'attention' } }),
  },
  {
    path: '/power',
    redirect: (to) => ({ name: RouteName.GroupDashboard, query: { ...to.query, lens: 'power' } }),
  },
  {
    path: '/groupdashboard',
    alias: '/home',
    name: RouteName.GroupDashboard,
    component: () => import('@/components/home/GroupDashboard.vue'),
    meta: { title: 'Home', requiresAuth: true },
  },
  {
    path: '/devicedashboard',
    redirect: (to) => ({ name: RouteName.GroupDashboard, query: { ...to.query, lens: 'devices' } }),
  },
  {
    path: '/devicelist',
    redirect: (to) => ({ name: RouteName.GroupDashboard, query: { ...to.query, lens: 'devices', layout: 'table' } }),
  },
  {
    path: '/devicepage/:id',
    name: RouteName.DevicePage,
    component: () => import('@/components/device/DevicePage.vue'),
    props: true,
    meta: { title: 'Device', requiresAuth: true },
  },
  // Kept for old links: the single-device view is now the device page.
  { path: '/deviceview/:id', name: RouteName.DeviceView, redirect: (to) => ({ name: RouteName.DevicePage, params: { id: to.params.id } }) },
  {
    path: '/viewer',
    name: RouteName.Viewer,
    component: () => import('@/components/automations/AutomationList.vue'),
    meta: { title: 'Automations', requiresAuth: true },
  },
  {
    path: '/creator',
    name: RouteName.Creator,
    component: () => import('@/components/automations/AutomationCreator.vue'),
    meta: { title: 'New automation', requiresAuth: true },
  },
  {
    path: '/editor/:id',
    name: RouteName.Editor,
    component: () => import('@/components/automations/editor/AutomationEditor.vue'),
    props: true,
    meta: { title: 'Automation', requiresAuth: true },
  },
  {
    path: '/assistant',
    name: RouteName.Assistant,
    component: () => import('@/components/assistant/AssistantView.vue'),
    meta: { title: 'Assistant', requiresAuth: true },
  },
  {
    path: '/consoleviewer',
    name: RouteName.ConsoleViewer,
    component: () => import('@/components/hub/console/ConsoleViewer.vue'),
    meta: { title: 'Logs', requiresAuth: true },
  },
  {
    path: '/settings',
    name: RouteName.Settings,
    component: () => import('@/components/hub/settings/Settings.vue'),
    meta: { title: 'Settings', requiresAuth: true },
  },
  {
    path: '/panel',
    name: RouteName.Panel,
    component: () => import('@/components/panel/PanelMode.vue'),
    meta: { title: 'Panel', requiresAuth: true, layout: 'panel' },
  },
  // Named links use Integrations; aliases preserve existing authenticated bookmarks/deep links.
  {
    path: '/wireless',
    name: RouteName.Wireless,
    component: () => import('@/components/wireless/WirelessViewer.vue'),
    meta: { title: 'Wireless', requiresAuth: true },
  },
  {
    path: '/integrations', alias: '/connections', name: RouteName.Integrations, component: () => import('@/components/integrations/connections/ConnectionsPage.vue'), meta: { title: 'Integrations', requiresAuth: true } },
  { path: '/integrations/setup/:id', alias: '/connections/setup/:id', name: RouteName.IntegrationSetup, component: () => import('@/components/integrations/connections/ConnectionSetup.vue'), meta: { title: 'Set up integration', requiresAuth: true } },
  { path: '/integrations/providers/:type/:provider', alias: '/connections/providers/:type/:provider', name: RouteName.IntegrationProvider, component: () => import('@/components/integrations/provider/ProviderEditor.vue'), meta: { title: 'Configure operations', requiresAuth: true } },
  { path: '/integrations/providers/:type/:provider/help', alias: '/connections/providers/:type/:provider/help', name: RouteName.IntegrationHelp, component: () => import('@/components/integrations/help/IntegrationsHelp.vue'), meta: { title: 'Integrations help', requiresAuth: true } },
  { path: '/integrations/:id', alias: '/connections/:id', name: RouteName.Integration, component: () => import('@/components/integrations/connections/ConnectionDetail.vue'), meta: { title: 'Integration', requiresAuth: true } },
  { path: '/integrations/:pathMatch(.*)*', alias: '/connections/:pathMatch(.*)*', name: RouteName.IntegrationNotFound, component: () => import('@/components/integrations/connections/ConnectionNotFound.vue'), meta: { title: 'Integrations', requiresAuth: true } },
  { path: '/:pathMatch(.*)*', redirect: { name: RouteName.GroupDashboard } },
];

export const router = createRouter({
  history: createWebHistory(),
  routes,
});

router.beforeEach((to) => {
  // Spec 144: the mesh map moved out of the device lens into Settings; keep old links working.
  if (to.name === RouteName.GroupDashboard && to.query.lens === 'devices' && to.query.layout === 'map') {
    return { name: RouteName.Settings, query: { section: 'zigbee-network' } };
  }
  const isAuthenticated = store.getters['auth/isAuthenticated']();
  if (to.meta.requiresAuth && !isAuthenticated) {
    return { name: RouteName.Login, query: to.fullPath !== '/' ? { redirect: to.fullPath } : undefined };
  }
  if (to.meta.public && isAuthenticated && to.name === RouteName.Login) {
    return postLoginTarget(to.query.redirect, useDefaultView().preferred.value);
  }
  return true;
});

router.afterEach((to) => {
  document.title = to.meta.title ? `${to.meta.title} · NodeHerder` : 'NodeHerder';
});

export default router;
