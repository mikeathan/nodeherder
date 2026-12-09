<script setup lang="ts">
  /*
   * Place picker for the hub location (spec 104): search a town or UK
   * postcode, pick a result, and the parent draft carries the resolved
   * place. Coordinates are never typed or shown as editable fields — the
   * saved place is presented by name only. `pickedPlace` is tri-state:
   * undefined = unchanged, a place = newly picked, null = cleared.
   */
  import { computed, onBeforeUnmount, ref } from 'vue';
  import UiButton from '@/components/ui/UiButton.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import { searchPlaces, type PlaceOption } from '@/services/location.service';
  import type { HubLocationType } from '@/types/settings.type';

  const props = defineProps<{
    savedPlace: HubLocationType | null;
    pickedPlace: HubLocationType | null | undefined;
    disabled?: boolean;
  }>();
  const emit = defineEmits<{
    pick: [place: PlaceOption];
    clear: [];
  }>();

  const query = ref('');
  const results = ref<PlaceOption[] | null>(null);
  const busy = ref(false);
  const error = ref('');
  /** Monotonic search token: stale replies (typed again meanwhile) are dropped. */
  const searchToken = ref(0);
  /** In-flight request; a new search or unmount aborts it. */
  let controller: AbortController | null = null;
  onBeforeUnmount(() => controller?.abort());

  const effectivePlace = computed(() => (props.pickedPlace !== undefined ? props.pickedPlace : props.savedPlace));
  const effectiveLabel = computed(() => effectivePlace.value?.label ?? '');

  async function search() {
    const term = query.value.trim();
    if (term.length < 2) {
      error.value = 'Enter a town or postcode of at least 2 characters.';
      results.value = null;
      return;
    }
    const token = ++searchToken.value;
    controller?.abort();
    controller = new AbortController();
    busy.value = true;
    error.value = '';
    try {
      const places = await searchPlaces(term, controller.signal);
      if (token !== searchToken.value) return;
      results.value = places;
    } catch (err) {
      if (token !== searchToken.value || (err instanceof DOMException && err.name === 'AbortError')) return;
      results.value = null;
      error.value = err instanceof Error ? err.message : 'Location search failed.';
    } finally {
      if (token === searchToken.value) busy.value = false;
    }
  }

  function pick(place: PlaceOption) {
    emit('pick', place);
    results.value = null;
    query.value = '';
    error.value = '';
  }

  function clear() {
    emit('clear');
    results.value = null;
    error.value = '';
  }
</script>

<template>
  <div class="nh-location-picker">
    <p v-if="effectivePlace" class="nh-inline" role="status">
      <UiIcon name="pin" />
      <span><strong>{{ effectiveLabel }}</strong> <span class="nh-muted">— used for sun triggers.</span></span>
      <UiButton size="sm" variant="ghost" icon="delete" label="Remove place" :disabled="disabled" @click="clear" />
    </p>
    <p v-else class="nh-help">No place saved yet. Sun triggers need one before they can fire.</p>

    <!-- Deliberately not a <form>: this picker sits inside the hub-settings
         form, and nested forms are invalid HTML. Enter in the field runs
         the search; the button is an ordinary button (review M4).
         NOTE: keep the keyboard handler in sync with the button. -->
    <div class="nh-inline">
      <input
        id="hub-location-search"
        v-model="query"
        class="nh-input"
        type="search"
        autocomplete="off"
        spellcheck="false"
        placeholder="Town or postcode, e.g. Sheffield or S8 1AA"
        aria-label="Town or postcode"
        :disabled="disabled || busy"
        @input="error = ''"
        @keydown.enter.prevent="search" />
      <UiButton type="button" icon="search" :disabled="disabled || busy" @click="search">Search</UiButton>
    </div>

    <p v-if="busy" class="nh-muted" role="status">Searching…</p>
    <p v-else-if="error" class="nh-err" role="alert">{{ error }}</p>
    <template v-else-if="results !== null">
      <p v-if="results.length === 0" class="nh-help" role="status">No places found. Try a nearby town or a full postcode.</p>
      <ul v-else class="nh-location-results">
        <li v-for="place in results" :key="`${place.label}-${place.latitude}-${place.longitude}`">
          <UiButton variant="ghost" @click="pick(place)">{{ place.label }}</UiButton>
        </li>
      </ul>
    </template>
  </div>
</template>

<style scoped>
  .nh-location-results {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.15rem;
    margin: 0.35rem 0 0;
    padding: 0;
    list-style: none;
  }
</style>
