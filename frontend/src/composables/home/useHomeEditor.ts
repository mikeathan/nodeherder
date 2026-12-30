import { computed, readonly, ref, type Ref } from 'vue';
import type { HomeBlock, HomeCard, HomeCardSize } from '@/types/home';
import type { DeviceGroupsLayout } from '@/types/groups';
import type { HomeLayoutScope } from './useHomeLayout';
import { confirm } from '../useConfirm';
import { findDevice } from '@/composables/useHub';
import { quietReadingFacts } from '@/domain/home/quietReading';
import {
  addGroup,
  groupNameError,
  homeBlockGroupId,
  newGroupId,
  renameGroup,
} from '@/domain/groups';
import {
  addHomeCards,
  addHomeGroupArea,
  findHomePlacement,
  homeAreaNameError,
  homeCardSizeError,
  moveHomeBlock,
  moveHomeCard,
  nameHomeArea,
  reorderHomeBlocks,
  reorderHomeCards,
  withoutHomeBlock,
  withoutHomeCard,
} from '@/domain/home/layout';

/** Optional canonical group integration; Home editors without it keep local-only area behavior. */
export interface HomeEditorGroups {
  layout: Readonly<Ref<DeviceGroupsLayout | null>>;
  error?: Readonly<Ref<string | null>>;
  busy?: Readonly<Ref<boolean>>;
  save(proposal: DeviceGroupsLayout): Promise<boolean>;
  load(): Promise<boolean>;
}

/** Coordinate Home edit dialogs and named commands. Domain helpers create proposals; the session
 * owns persistence and accepted state. Dialogs close only after an accepted save. */
export function useHomeEditor(
  home: Pick<HomeLayoutScope, 'layout' | 'save'>,
  editing: Ref<boolean>,
  groups?: HomeEditorGroups
) {
  const areaDialogOpen = ref(false);
  const areaToRename = ref<HomeBlock | null>(null);
  const addDialog = ref<{ destination: string | null } | null>(null);
  const cardToMove = ref<HomeCard | null>(null);
  const pendingGroupId = ref<string | null>(null);
  const areaError = ref<string | null>(null);
  const addDestination = computed(() =>
    home.layout.value.blocks.find((block) => block.id === addDialog.value?.destination)
  );

  /** Enter the layout editor; refresh pausing is supplied to the page session by the caller. */
  function begin() {
    editing.value = true;
  }

  /** Leave the editor; already accepted save-as-you-go changes remain persisted. */
  function finish() {
    editing.value = false;
  }

  /** Open an empty name dialog for a new area. */
  function createArea() {
    areaToRename.value = null;
    pendingGroupId.value = groups ? newGroupId() : null;
    areaError.value = null;
    areaDialogOpen.value = true;
  }

  /** Open a rename dialog for one existing stable area identity. */
  function renameArea(area: HomeBlock) {
    areaToRename.value = area;
    pendingGroupId.value = null;
    areaError.value = null;
    areaDialogOpen.value = true;
  }

  /** Dismiss an area dialog without creating a proposal. */
  function closeArea() {
    areaDialogOpen.value = false;
    areaToRename.value = null;
    pendingGroupId.value = null;
    areaError.value = null;
  }

  /** Validate the entered label against current accepted areas and canonical groups. */
  function validateAreaName(name: string): string | null {
    const boundId = areaToRename.value
      ? homeBlockGroupId(areaToRename.value, groups?.layout.value ?? null)
      : pendingGroupId.value ?? undefined;
    if (groups?.layout.value) {
      const groupError = groupNameError(groups.layout.value, name, boundId);
      if (groupError) return groupError;
    }
    return homeAreaNameError(home.layout.value, name, areaToRename.value?.id);
  }

  /** Create or rename the selected area; a failed save retains the open dialog and input. */
  async function saveAreaName(name: string) {
    areaError.value = null;
    if (groups) {
      if (!groups.layout.value && !(await groups.load())) {
        areaError.value = groups.error?.value ?? 'Groups could not be loaded.';
        return;
      }
      const layout = groups.layout.value;
      if (!layout) {
        areaError.value = 'Groups could not be loaded.';
        return;
      }
      const validation = validateAreaName(name);
      if (validation) {
        areaError.value = validation;
        return;
      }
      const existing = areaToRename.value;
      if (existing) {
        const boundId = homeBlockGroupId(existing, layout);
        if (boundId) {
          if (await groups.save(renameGroup(layout, boundId, name))) closeArea();
          else areaError.value = groups.error?.value ?? 'Groups could not be saved.';
          return;
        }
      } else {
        const groupId = pendingGroupId.value ?? newGroupId();
        pendingGroupId.value = groupId;
        const existingGroup = layout.groups.find((group) => group.id === groupId);
        if (!existingGroup) {
          if (!(await groups.save(addGroup(layout, name, groupId)))) {
            areaError.value = groups.error?.value ?? 'Groups could not be saved.';
            return;
          }
        } else if (existingGroup.name !== name.trim()) {
          if (!(await groups.save(renameGroup(layout, groupId, name)))) {
            areaError.value = groups.error?.value ?? 'Groups could not be saved.';
            return;
          }
        }
        const proposal = addHomeGroupArea(home.layout.value, groupId, name, groupId);
        if (await home.save(proposal)) closeArea();
        return;
      }
    }
    const proposal = nameHomeArea(home.layout.value, name, areaToRename.value?.id);
    if (await home.save(proposal)) closeArea();
  }

  /** Confirm removal of an area's placements, preserving its devices/integrations at their sources. */
  async function removeArea(area: HomeBlock) {
    const accepted = await confirm({
      title: `Delete ${area.name}?`,
      message:
        'The area and its card placements are removed from Home and panel. Its group, devices, integrations and saved results are kept.',
      confirmLabel: 'Delete area',
      danger: true,
    });
    if (accepted) await home.save(withoutHomeBlock(home.layout.value, area.id));
  }

  /** Open the picker for one area, or null for standalone cards on Home. */
  function openAddCards(destination: string | null) {
    addDialog.value = { destination };
  }

  /** Dismiss the picker without changing accepted membership. */
  function closeAddCards() {
    addDialog.value = null;
  }

  /** Place selected source references at the selected destination, retaining the picker on failure. */
  async function addCards(cards: HomeCard[]) {
    if (!addDialog.value || cards.length === 0) return;
    const proposal = addHomeCards(home.layout.value, addDialog.value.destination, cards);
    if (await home.save(proposal)) closeAddCards();
  }

  /** Open placement/panel preferences for one card. */
  function openMoveCard(card: HomeCard) {
    cardToMove.value = card;
  }

  /** Dismiss placement preferences without changing membership. */
  function closeMoveCard() {
    cardToMove.value = null;
  }

  /** Move the selected card and update panel visibility and explicit size in one accepted transaction.
   * `size` null clears auto; undefined preserves an existing size unless the destination is standalone. */
  async function saveCardMove(destination: string | null, panel: boolean, size?: HomeCardSize | null) {
    const card = cardToMove.value;
    if (!card) return;
    const owner = findHomePlacement(home.layout.value.blocks, card.id)?.block;
    const keepSize = size === undefined && destination !== null && card.kind === 'device';
    const nextSize = keepSize ? undefined : destination === null || card.kind !== 'device' ? null : size ?? null;
    const factsFor = (candidate: HomeCard) => {
      if (candidate.kind !== 'device') return undefined;
      const entity = findDevice(candidate.device_id)?.exposes[candidate.expose];
      return entity ? quietReadingFacts(entity) : undefined;
    };
    const ownFacts = factsFor(card);
    if (nextSize === 'featured' && ownFacts?.binary) return;
    if (nextSize && owner?.id === destination && homeCardSizeError(home.layout.value, card.id, nextSize, ownFacts, factsFor)) {
      return;
    }
    const proposal = moveHomeCard(home.layout.value, card.id, destination, panel, undefined, nextSize);
    if (await home.save(proposal)) closeMoveCard();
  }

  /** Accept a drag transfer at its actual destination index; never save a transient source removal. */
  async function transferCard(placement: { id: string; index: number }, destination: string) {
    const accepted = findHomePlacement(home.layout.value.blocks, placement.id);
    if (!accepted) return;
    const { card } = accepted;
    await home.save(moveHomeCard(home.layout.value, card.id, destination, card.panel, placement.index));
  }

  /** Remove a placement; its source configuration/result is unaffected. */
  async function removeCard(id: string) {
    await home.save(withoutHomeCard(home.layout.value, id));
  }

  /** Confirm removal of a standalone placement without changing its source. */
  async function removeStandaloneCard(card: HomeCard, title: string) {
    const accepted = await confirm({
      title: `Delete ${title}?`,
      message: 'This card is removed from Home and panel. Its source and saved results are kept.',
      confirmLabel: 'Delete card',
      danger: true,
    });
    if (accepted) await removeCard(card.id);
  }

  /** Move a block by accepted reading-order positions. */
  async function moveBlock(from: number, to: number) {
    await home.save(moveHomeBlock(home.layout.value, from, to));
  }

  /** Persist an owned drag order of block IDs. */
  async function reorderBlocks(ids: readonly string[]) {
    await home.save(reorderHomeBlocks(home.layout.value, ids));
  }

  /** Persist only the existing card IDs in an area's new order. */
  async function reorderCards(groupId: string, cards: readonly HomeCard[]) {
    await home.save(
      reorderHomeCards(
        home.layout.value,
        groupId,
        cards.map((card) => card.id)
      )
    );
  }

  return {
    areaDialogOpen: readonly(areaDialogOpen),
    areaError: readonly(areaError),
    areaToRename: readonly(areaToRename),
    addDialog: readonly(addDialog),
    addDestination,
    cardToMove: readonly(cardToMove),
    begin,
    finish,
    createArea,
    renameArea,
    closeArea,
    validateAreaName,
    saveAreaName,
    removeArea,
    openAddCards,
    closeAddCards,
    addCards,
    openMoveCard,
    closeMoveCard,
    saveCardMove,
    transferCard,
    removeCard,
    removeStandaloneCard,
    moveBlock,
    reorderBlocks,
    reorderCards,
  };
}
