<script setup lang="ts">
  import { computed, ref, watch } from 'vue';
  import { findDevice } from '@/composables/useHub';
  import { findHomePlacement, homeCardSizeOptions } from '@/domain/home/layout';
  import { quietReadingFacts } from '@/domain/home/quietReading';
  import type { HomeBlock, HomeCard, HomeCardSize } from '@/types/home';
  import UiDialog from '@/components/ui/UiDialog.vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiSelect from '@/components/ui/UiSelect.vue';

  const props = defineProps<{ card: HomeCard | null; blocks: readonly HomeBlock[]; busy: boolean }>();
  const emit = defineEmits<{ close: []; save: [destination: string | null, panel: boolean, size: HomeCardSize | null] }>();
  const destination = ref<string | null>(null);
  const panel = ref(true);
  const size = ref<HomeCardSize | null>(null);
  const choices = computed(() => [
    { value: null, label: 'Directly on Home' },
    ...props.blocks.filter((block) => block.kind === 'group').map((block) => ({ value: block.id, label: block.name })),
  ]);
  const destinationBlock = computed(() =>
    destination.value === null ? null : props.blocks.find((block) => block.id === destination.value) ?? null
  );
  function factsFor(card: HomeCard) {
    if (card.kind !== 'device') return undefined;
    const entity = findDevice(card.device_id)?.exposes[card.expose];
    return entity ? quietReadingFacts(entity) : undefined;
  }
  const cardFacts = computed(() => (props.card ? factsFor(props.card) : undefined));
  const allowTall = computed(() => !!cardFacts.value && !cardFacts.value.binary && cardFacts.value.shortValue);
  // Unknown facts preserve an existing Featured size but never allow choosing it anew.
  const allowFeatured = computed(() =>
    cardFacts.value ? !cardFacts.value.binary : props.card?.size === 'featured'
  );
  const sizeOptions = computed(() =>
    homeCardSizeOptions(props.card, destinationBlock.value, allowTall.value, allowFeatured.value, factsFor)
  );
  /** The select reflects only currently valid options while `size` remembers the operator's pick. */
  const sizeModel = computed<HomeCardSize | null>({
    get: () => (sizeOptions.value.some((option) => option.value === size.value) ? size.value : null),
    set: (value) => {
      size.value = value;
    },
  });
  watch(
    () => props.card,
    (card) => {
      const placement = card ? findHomePlacement(props.blocks, card.id) : null;
      const owner = placement?.block;
      destination.value = owner?.kind === 'group' ? owner.id : null;
      panel.value = card?.panel ?? true;
      size.value = card?.size ?? null;
    }
  );
  function save() {
    emit('save', destination.value, panel.value, sizeOptions.value.length ? sizeModel.value : null);
  }
</script>

<template>
  <UiDialog :open="!!card" title="Move card" @close="emit('close')">
    <form id="move-home-card" @submit.prevent="save">
      <label class="nh-label" for="home-card-destination">Place card</label>
      <UiSelect id="home-card-destination" v-model="destination" :options="choices" :disabled="busy" />
      <template v-if="sizeOptions.length">
        <label class="nh-label nh-home-size-label" for="home-card-size">Card size</label>
        <UiSelect id="home-card-size" v-model="sizeModel" :options="sizeOptions" :disabled="busy" />
        <p class="nh-muted nh-home-size-help">Size belongs to this card and stays with it if you drag it to another spot.</p>
      </template>
      <label class="nh-home-panel-check">
        <input v-model="panel" type="checkbox" :disabled="busy" />
        Show this card in panel mode
      </label>
      <p class="nh-muted">
        Moving a card keeps its source and current result. Panel visibility does not change its Home position.
      </p>
    </form>
    <template #footer>
      <UiButton :disabled="busy" @click="emit('close')">Cancel</UiButton>
      <UiButton variant="primary" type="submit" form="move-home-card" :disabled="busy">Save placement</UiButton>
    </template>
  </UiDialog>
</template>

<style scoped>
  .nh-home-size-label { display: block; margin-top: 1rem; }
  .nh-home-size-help { margin-top: 0.35rem; }
  .nh-home-panel-check {
    display: flex;
    align-items: center;
    gap: 0.6rem;
    margin: 1.2rem 0;
    min-height: 2.75rem;
  }
  .nh-home-panel-check input {
    accent-color: var(--nh-accent);
    width: 1.1rem;
    height: 1.1rem;
  }
</style>
