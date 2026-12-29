<script setup lang="ts">
  /* Built-in automation template gallery (spec 154). */
  import { ref } from 'vue';
  import type { AutomationTemplate } from '@/domain/automation-templates';
  import { AUTOMATION_TEMPLATES, TEMPLATE_SLOTS } from '@/domain/automation-templates';
  import { ICONS, exposeIcon } from '@/components/ui/icons';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiChip from '@/components/ui/UiChip.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import AutomationTemplateDialog from './AutomationTemplateDialog.vue';

  const active = ref<AutomationTemplate | null>(null);

  const TEMPLATE_ICONS: Record<AutomationTemplate['id'], string> = {
    'motion-light': ICONS.presence,
    'button-light': exposeIcon('action'),
    'sunset-light': ICONS.weatherSunset,
    'door-notify': ICONS.bell,
    'temperature-alert': ICONS.weatherTemperature,
  };
</script>

<template>
  <section class="nh-tpl-section" aria-labelledby="nh-tpl-heading">
    <div class="nh-tpl-head">
      <h2 id="nh-tpl-heading" class="nh-tpl-title">Start from a template</h2>
      <p class="nh-help">Pick a common rule, choose the devices it uses, then review it in the editor before turning it on.</p>
    </div>
    <ul class="nh-tpl-grid">
      <li v-for="template in AUTOMATION_TEMPLATES" :key="template.id">
        <article class="nh-tpl-card" :aria-labelledby="`nh-tpl-name-${template.id}`">
          <span class="nh-tpl-ic" aria-hidden="true"><UiIcon :path="TEMPLATE_ICONS[template.id]" /></span>
          <h3 :id="`nh-tpl-name-${template.id}`" class="nh-tpl-name">{{ template.name }}</h3>
          <p class="nh-tpl-summary">{{ template.summary }}</p>
          <ul class="nh-tpl-slots" :aria-label="`Devices needed for ${template.name}`">
            <li v-for="slotKey in template.slots" :key="slotKey">
              <UiChip tone="muted">{{ TEMPLATE_SLOTS[slotKey].label }}</UiChip>
            </li>
          </ul>
          <UiButton size="sm" icon="add" class="nh-tpl-use" @click="active = template">
            Use template<span class="sr-only"> {{ template.name }}</span>
          </UiButton>
        </article>
      </li>
    </ul>
    <AutomationTemplateDialog v-if="active" :key="active.id" :template="active" @close="active = null" />
  </section>
</template>

<style scoped>
  .nh-tpl-section {
    margin-bottom: calc(var(--nh-space) * 1.3);
  }
  .nh-tpl-head {
    display: flex;
    flex-direction: column;
    gap: 0.2rem;
    margin-bottom: 0.75rem;
  }
  .nh-tpl-title {
    margin: 0;
    font-size: 1.05rem;
    font-weight: 700;
  }
  .nh-tpl-grid {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 15rem), 1fr));
    gap: 0.75rem;
  }
  .nh-tpl-grid > li {
    display: flex;
    min-width: 0;
  }
  .nh-tpl-card {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    width: 100%;
    min-width: 0;
    padding: 0.85rem;
    background: var(--nh-surface);
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-l);
    box-shadow: var(--nh-shadow-1);
  }
  .nh-tpl-ic {
    display: grid;
    place-items: center;
    width: 2.2rem;
    height: 2.2rem;
    border-radius: var(--nh-radius-m);
    background: var(--nh-accent-soft);
    color: var(--nh-accent);
    flex: none;
  }
  .nh-tpl-name {
    margin: 0;
    font-size: 0.95rem;
    font-weight: 650;
    line-height: 1.3;
  }
  .nh-tpl-summary {
    margin: 0;
    color: var(--nh-text-muted);
    font-size: 0.82rem;
    line-height: 1.45;
    flex: 1;
  }
  .nh-tpl-slots {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: 0.3rem;
  }
  .nh-tpl-use {
    align-self: flex-start;
  }
</style>
