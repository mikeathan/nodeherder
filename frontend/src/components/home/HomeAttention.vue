<script setup lang="ts">
  /*
   * Attention lens: the previous Overview content, now part of Home. It answers "is anything
   * wrong, and what first?" using the shared overview domain ranking. It never talks to a page
   * header or route of its own; links return to the devices lens or a device page.
   */
  import { computed, onBeforeUnmount, ref } from 'vue';
  import { store } from '@/store';
  import { RouteName } from '@/types/router';
  import type { Automations } from '@/types/automation.type';
  import { useHub } from '@/composables/useHub';
  import { useDashboardGroups } from '@/composables/useDashboardGroups';
  import { useAutomationsLoader } from '@/composables/useAutomations';
  import { useNow } from '@/composables/useClock';
  import { useHubTimezone } from '@/composables/useHubTimezone';
  import { useMediaQuery } from '@/composables/useMediaQuery';
  import { zonedFormatter } from '@/utils/display-time';
  import type { NetworkSummary } from '@/domain/network';
  import { freshnessPolicy, reportFreshness } from '@/domain/devices/freshness';
  import { OVERVIEW_REASON_LABEL, type OverviewIssue } from '@/domain/overview';
  import { deviceIcon } from '@/components/ui/icons';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import RelativeTime from '@/components/ui/RelativeTime.vue';
  import NotificationDigest from '@/components/overview/NotificationDigest.vue';
  import ActivityFeed from '@/components/overview/ActivityFeed.vue';

  const { issues, summary } = defineProps<{ issues: OverviewIssue[]; summary: NetworkSummary }>();
  const { devices, isDeviceDisabled } = useHub();
  const { groups } = useDashboardGroups();
  const automations = useAutomationsLoader();
  const now = useNow();
  const { timezone } = useHubTimezone();
  const startHere = ref<HTMLElement | null>(null);
  const reviewHighlighted = ref(false);
  let reviewTimer: ReturnType<typeof setTimeout> | null = null;
  const reduceMotion = useMediaQuery('(prefers-reduced-motion: reduce)');

  const top = computed(() => issues.slice(0, 3));
  const remaining = computed(() => Math.max(0, issues.length - top.value.length));
  const enabledRules = computed(() => (automations.value as Automations).filter((automation) => automation.enabled).length);
  const freshnessCounts = computed(() =>
    devices.value.reduce(
      (counts, device) => {
        if (device.availability !== 'online' || isDeviceDisabled(device.id)) return counts;
        const freshness = reportFreshness(device.last_seen, now.value, freshnessPolicy(device));
        if (freshness === 'quiet') counts.quiet += 1;
        if (freshness === 'stale') counts.stale += 1;
        return counts;
      },
      { quiet: 0, stale: 0 }
    )
  );
  const mcp = computed(() => store.getters['hub/mcpStatus']());
  const lastSynced = computed(() => store.getters['hub/lastSyncedAt']() as number | null);
  const snapshot = computed(() =>
    lastSynced.value === null
      ? 'waiting for the first sync'
      : `snapshot ${zonedFormatter(timezone.value, { hour: '2-digit', minute: '2-digit' }).format(new Date(lastSynced.value))}`
  );

  /** Device lens URL for one status bucket; the devices lens owns the filters. */
  function devicesLink(status?: string) {
    return {
      name: RouteName.GroupDashboard,
      query: { lens: 'devices', ...(status ? { status } : {}) },
    };
  }

  /**
   * Moves focus to the ranked list. The app's main element owns scroll, so native hash
   * navigation is inert; the short highlight makes the action visible even when the list is
   * already on screen.
   */
  function reviewInOrder() {
    const section = startHere.value;
    if (!section) return;
    section.scrollIntoView({ behavior: reduceMotion.value ? 'auto' : 'smooth', block: 'start' });
    reviewHighlighted.value = true;
    if (reviewTimer !== null) clearTimeout(reviewTimer);
    reviewTimer = setTimeout(() => {
      reviewHighlighted.value = false;
      reviewTimer = null;
    }, 1600);
    const heading = section.querySelector<HTMLElement>('h2');
    heading?.setAttribute('tabindex', '-1');
    heading?.focus({ preventScroll: true });
  }
  onBeforeUnmount(() => {
    if (reviewTimer !== null) clearTimeout(reviewTimer);
  });

  /** Short, human breakdown used by the verdict; it never claims a cause the data lacks. */
  const breakdown = computed(() => {
    const counts = new Map<string, number>();
    for (const issue of issues) counts.set(issue.reason, (counts.get(issue.reason) ?? 0) + 1);
    return [...counts.entries()].map(([reason, count]) => `${count} ${OVERVIEW_REASON_LABEL[reason as keyof typeof OVERVIEW_REASON_LABEL].toLowerCase()}`).join(' · ');
  });
</script>

<template>
  <div class="nh-attention">
    <NotificationDigest />

    <section class="nh-verdict" :class="{ 'is-clear': !issues.length }" aria-labelledby="nh-attention-title">
      <span class="nh-verdict-ic"><UiIcon :name="issues.length ? 'warn' : 'check'" /></span>
      <div class="nh-verdict-tx">
        <h2 id="nh-attention-title" tabindex="-1">{{ issues.length ? `${issues.length} thing${issues.length === 1 ? '' : 's'} need a look` : 'Everything looks fine' }}</h2>
        <p v-if="issues.length">{{ breakdown }}</p>
        <p v-else>{{ summary.online }} of {{ summary.total }} devices reporting · {{ enabledRules }} automations on · {{ snapshot }}.</p>
      </div>
      <UiButton v-if="issues.length" aria-controls="nh-start-here" @click="reviewInOrder">Review in order</UiButton>
    </section>

    <section v-if="top.length" id="nh-start-here" ref="startHere" class="nh-start" :class="{ 'is-target': reviewHighlighted }" aria-labelledby="nh-start-title">
      <header>
        <h2 id="nh-start-title">Start here</h2>
        <span>{{ top.length }} of {{ issues.length }}</span>
      </header>
      <ul>
        <li v-for="issue in top" :key="issue.device.id">
          <RouterLink :to="{ name: RouteName.DevicePage, params: { id: issue.device.id } }" class="nh-start-row">
            <span class="nh-start-ic" :class="`is-${issue.reason}`"><UiIcon :path="deviceIcon(issue.device)" /></span>
            <span class="nh-start-tx">
              <b>{{ issue.device.friendly_name }}</b>
              <small>
                {{ OVERVIEW_REASON_LABEL[issue.reason] }}
                <template v-if="issue.device.last_seen"> · last seen <RelativeTime :value="issue.device.last_seen" /></template>
              </small>
            </span>
            <UiIcon name="chevronRight" class="nh-muted" />
          </RouterLink>
        </li>
      </ul>
      <RouterLink v-if="remaining" :to="devicesLink('attention')" class="nh-start-more">
        Show {{ remaining }} more
      </RouterLink>
    </section>

    <div class="nh-health-line">
      <RouterLink :to="devicesLink()">{{ summary.total }} devices</RouterLink>
      <span aria-hidden="true">·</span>
      <RouterLink :to="devicesLink('online')">{{ summary.online }} online</RouterLink>
      <template v-if="summary.starting">
        <span aria-hidden="true">·</span>
        <RouterLink :to="devicesLink('starting')">{{ summary.starting }} starting</RouterLink>
      </template>
      <template v-if="summary.unknown">
        <span aria-hidden="true">·</span>
        <RouterLink :to="devicesLink('unknown')">{{ summary.unknown }} unknown</RouterLink>
      </template>
      <template v-if="summary.disabled">
        <span aria-hidden="true">·</span>
        <RouterLink :to="devicesLink('disabled')">{{ summary.disabled }} disabled</RouterLink>
      </template>
      <template v-if="freshnessCounts.quiet">
        <span aria-hidden="true">·</span>
        <RouterLink :to="devicesLink('quiet')">{{ freshnessCounts.quiet }} quiet</RouterLink>
      </template>
      <template v-if="freshnessCounts.stale">
        <span aria-hidden="true">·</span>
        <RouterLink :to="devicesLink('stale')">{{ freshnessCounts.stale }} stale</RouterLink>
      </template>
      <template v-if="summary.notReporting">
        <span aria-hidden="true">·</span>
        <RouterLink :to="devicesLink('not-reporting')">{{ summary.notReporting }} not reporting</RouterLink>
      </template>
      <template v-if="summary.offline">
        <span aria-hidden="true">·</span>
        <RouterLink :to="devicesLink('offline')">{{ summary.offline }} offline</RouterLink>
      </template>
      <span aria-hidden="true">|</span>
      <RouterLink :to="{ name: RouteName.Viewer }">{{ enabledRules }} of {{ automations.length }} automations on</RouterLink>
      <span aria-hidden="true">|</span>
      <RouterLink :to="{ name: RouteName.GroupDashboard }">{{ groups.length }} sections</RouterLink>
      <span aria-hidden="true">|</span>
      <RouterLink :to="{ name: RouteName.Settings }">MCP {{ mcp?.running ? 'on' : 'off' }}</RouterLink>
    </div>

    <section class="nh-recent" aria-label="Recent activity">
      <ActivityFeed />
    </section>
  </div>
</template>

<style scoped>
  .nh-attention {
    max-width: 62rem;
  }
  .nh-verdict {
    display: flex;
    align-items: center;
    gap: 0.9rem;
    padding: 1rem 1.1rem;
    border: var(--nh-border-w) solid color-mix(in srgb, var(--nh-warn) 32%, transparent);
    background: linear-gradient(120deg, var(--nh-warn-soft), transparent);
    border-radius: var(--nh-radius-l);
    margin-bottom: var(--nh-space);
  }
  .nh-verdict.is-clear {
    border-color: color-mix(in srgb, var(--nh-ok) 30%, transparent);
    background: linear-gradient(120deg, var(--nh-ok-soft), transparent);
  }
  .nh-verdict-ic {
    width: 2.6rem;
    height: 2.6rem;
    border-radius: 0.75rem;
    display: grid;
    place-items: center;
    flex: none;
    background: var(--nh-warn-soft);
    color: var(--nh-warn);
  }
  .nh-verdict.is-clear .nh-verdict-ic {
    background: var(--nh-ok-soft);
    color: var(--nh-ok);
  }
  .nh-verdict-tx {
    flex: 1;
    min-width: 0;
  }
  .nh-verdict-tx h2 {
    font-size: 1.1rem;
    font-weight: 700;
  }
  .nh-verdict-tx h2:focus-visible {
    outline: 2px solid var(--nh-focus);
    outline-offset: 2px;
  }
  .nh-verdict-tx p {
    margin: 0.15rem 0 0;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
  }
  .nh-start {
    margin-bottom: var(--nh-space);
  }
  .nh-start header {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    margin-bottom: 0.4rem;
  }
  .nh-start header h2 {
    font-size: 0.85rem;
    font-weight: 700;
  }
  .nh-start header span {
    color: var(--nh-text-muted);
    font-size: 0.72rem;
    margin-left: auto;
  }
  .nh-start ul {
    list-style: none;
    margin: 0;
    padding: 0;
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface);
    overflow: hidden;
  }
  .nh-start.is-target ul {
    border-color: var(--nh-accent);
    animation: nh-review-flash 1.4s ease-out;
  }
  @keyframes nh-review-flash {
    0% {
      box-shadow: 0 0 0 0 var(--nh-accent-soft);
    }
    25% {
      box-shadow: 0 0 0 5px var(--nh-accent-soft);
    }
    100% {
      box-shadow: 0 0 0 0 transparent;
    }
  }
  @media (prefers-reduced-motion: reduce) {
    .nh-start.is-target ul {
      animation: none;
      box-shadow: 0 0 0 3px var(--nh-accent-soft);
    }
  }
  .nh-start li + li {
    border-top: var(--nh-border-w) solid var(--nh-border);
  }
  .nh-start-row {
    display: flex;
    align-items: center;
    gap: 0.7rem;
    padding: 0.65rem 0.75rem;
    color: inherit;
    text-decoration: none;
  }
  .nh-start-row:hover {
    background: var(--nh-surface-2);
  }
  .nh-start-ic {
    width: 2rem;
    height: 2rem;
    border-radius: 0.55rem;
    display: grid;
    place-items: center;
    flex: none;
    background: var(--nh-surface-2);
    color: var(--nh-text-muted);
  }
  .nh-start-ic.is-offline,
  .nh-start-ic.is-stale {
    background: var(--nh-danger-soft);
    color: var(--nh-danger);
  }
  .nh-start-ic.is-not-reporting,
  .nh-start-ic.is-quiet,
  .nh-start-ic.is-low-battery,
  .nh-start-ic.is-weak-link {
    background: var(--nh-warn-soft);
    color: var(--nh-warn);
  }
  .nh-start-tx {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .nh-start-tx b {
    font-size: 0.85rem;
  }
  .nh-start-tx small {
    color: var(--nh-text-muted);
    font-size: 0.75rem;
  }
  .nh-start-more {
    display: inline-block;
    margin-top: 0.45rem;
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--nh-accent);
    text-decoration: none;
  }
  .nh-health-line {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.4rem;
    padding: 0.6rem 0.75rem;
    margin-bottom: var(--nh-space);
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-m);
    background: var(--nh-surface-2);
    font-size: 0.78rem;
    color: var(--nh-text-muted);
  }
  .nh-health-line a {
    color: var(--nh-text);
    text-decoration: none;
    border-bottom: 1px dotted var(--nh-border-strong);
  }
  .nh-health-line span {
    color: var(--nh-border-strong);
  }
  .nh-recent {
    margin-bottom: var(--nh-space);
  }
  @media (max-width: 640px) {
    .nh-verdict {
      align-items: flex-start;
      flex-wrap: wrap;
    }
  }
</style>
