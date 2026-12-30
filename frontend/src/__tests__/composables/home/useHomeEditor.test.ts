import { computed, ref } from 'vue';
import { useHomeEditor } from '@/composables/home/useHomeEditor';
import { confirm } from '@/composables/useConfirm';
import type { HomeLayout } from '@/types/home';
import type { DeviceGroupsLayout } from '@/types/groups';

jest.mock('@/composables/useConfirm', () => ({ confirm: jest.fn() }));
const confirmation = confirm as jest.MockedFunction<typeof confirm>;

function fixture() {
  const accepted = ref<HomeLayout>({
    version: 1,
    revision: 1,
    etag: 'one',
    blocks: [
      {
        id: 'area',
        kind: 'group',
        name: 'Test Area 2',
        cards: [{ id: 'light', kind: 'device', device_id: 'lamp', expose: 'state', panel: true }],
      },
      { id: 'garden', kind: 'group', name: 'Garden', cards: [] },
    ],
  });
  const save = jest.fn<Promise<boolean>, [HomeLayout]>().mockResolvedValue(false);
  const editing = ref(false);
  const editor = useHomeEditor({ layout: computed(() => accepted.value), save }, editing);
  return { accepted, save, editing, editor };
}

beforeEach(() => confirmation.mockReset());

test('failed area saves preserve accepted state and dialog; accepted saves close it', async () => {
  const { accepted, save, editor, editing } = fixture();
  editor.begin();
  expect(editing.value).toBe(true);
  editor.renameArea(accepted.value.blocks[0]);
  expect(editor.validateAreaName('Garden')).toBe('An area already has this name.');
  expect(editor.validateAreaName('Test Area 2')).toBeNull();
  await editor.saveAreaName('Lounge');
  expect(accepted.value.blocks[0].name).toBe('Test Area 2');
  expect(editor.areaDialogOpen.value).toBe(true);
  expect(save.mock.calls[0][0].blocks[0]).toMatchObject({ id: 'area', name: 'Lounge' });
  save.mockResolvedValue(true);
  await editor.saveAreaName('Lounge');
  expect(editor.areaDialogOpen.value).toBe(false);
  editor.finish();
  expect(editing.value).toBe(false);
});

test('card transfer creates one complete proposal while accepted membership remains intact', async () => {
  const { accepted, save, editor } = fixture();
  await editor.transferCard({ id: 'light', index: 0 }, 'garden');
  expect(save).toHaveBeenCalledTimes(1);
  const proposal = save.mock.calls[0][0];
  expect(proposal.blocks[0].cards).toHaveLength(0);
  expect(proposal.blocks[1].cards[0].id).toBe('light');
  expect(accepted.value.blocks[0].cards[0].id).toBe('light');
  expect(accepted.value.blocks[1].cards).toHaveLength(0);
});

test('cancelled deletion performs no save; confirmed deletion removes placements only', async () => {
  const { accepted, save, editor } = fixture();
  confirmation.mockResolvedValueOnce(false).mockResolvedValueOnce(true);
  await editor.removeArea(accepted.value.blocks[0]);
  expect(save).not.toHaveBeenCalled();
  await editor.removeArea(accepted.value.blocks[0]);
  expect(save.mock.calls[0][0].blocks.map((block) => block.id)).toEqual(['garden']);
  expect(accepted.value.blocks).toHaveLength(2);
});

test('new Home areas create canonical groups and bound renames/deletes keep groups', async () => {
  const accepted = ref<HomeLayout>({ version: 1, revision: 1, etag: 'one', blocks: [] });
  const groupsLayout = ref<DeviceGroupsLayout>({
    version: 1,
    revision: 1,
    etag: 'groups',
    groups: [],
    assignments: {},
  });
  const saveHome = jest.fn<Promise<boolean>, [HomeLayout]>().mockImplementation(async (proposal) => {
    accepted.value = proposal;
    return true;
  });
  const saveGroups = jest.fn<Promise<boolean>, [DeviceGroupsLayout]>().mockImplementation(async (proposal) => {
    groupsLayout.value = proposal;
    accepted.value = {
      ...accepted.value,
      blocks: accepted.value.blocks.map((block) => {
        const group = proposal.groups.find((entry) => entry.id === block.group_id);
        return group ? { ...block, name: group.name } : block;
      }),
    };
    return true;
  });
  const editor = useHomeEditor(
    { layout: computed(() => accepted.value), save: saveHome },
    ref(false),
    { layout: groupsLayout, save: saveGroups, load: async () => true }
  );
  editor.createArea();
  await editor.saveAreaName('Study');
  const created = accepted.value.blocks[0];
  expect(created).toMatchObject({ kind: 'group', name: 'Study' });
  expect(created.group_id).toBe(groupsLayout.value.groups[0].id);
  expect(saveGroups).toHaveBeenCalledTimes(1);

  editor.renameArea(created);
  await editor.saveAreaName('Office');
  expect(groupsLayout.value.groups[0].name).toBe('Office');
  expect(accepted.value.blocks[0].name).toBe('Office');
  expect(saveHome).toHaveBeenCalledTimes(1);

  confirmation.mockResolvedValueOnce(true);
  await editor.removeArea(accepted.value.blocks[0]);
  expect(accepted.value.blocks).toHaveLength(0);
  expect(groupsLayout.value.groups).toHaveLength(1);
});

test('group save failures surface in the area dialog and lazy loads revalidate names', async () => {
  const accepted = ref<HomeLayout>({ version: 1, revision: 1, etag: 'one', blocks: [] });
  const groupsLayout = ref<DeviceGroupsLayout | null>({
    version: 1,
    revision: 1,
    etag: 'groups',
    groups: [{ id: 'existing', name: 'Existing' }],
    assignments: {},
  });
  const groupsError = ref<string | null>(null);
  const saveGroups = jest.fn<Promise<boolean>, [DeviceGroupsLayout]>().mockImplementation(async () => {
    groupsError.value = 'Groups changed in another session.';
    return false;
  });
  const saveHome = jest.fn<Promise<boolean>, [HomeLayout]>().mockResolvedValue(true);
  const load = jest.fn(async () => true);
  const editor = useHomeEditor(
    { layout: computed(() => accepted.value), save: saveHome },
    ref(false),
    { layout: groupsLayout, error: groupsError, save: saveGroups, load }
  );
  editor.createArea();
  await editor.saveAreaName('Existing');
  expect(saveGroups).not.toHaveBeenCalled();
  expect(editor.areaDialogOpen.value).toBe(true);
  expect(editor.areaError.value).toBe('A group already has this name.');

  groupsLayout.value = null;
  load.mockImplementation(async () => {
    groupsLayout.value = {
      version: 1,
      revision: 1,
      etag: 'groups',
      groups: [{ id: 'existing', name: 'Existing' }],
      assignments: {},
    };
    return true;
  });
  await editor.saveAreaName('Existing');
  expect(saveGroups).not.toHaveBeenCalled();
  expect(editor.areaError.value).toBe('A group already has this name.');

  await editor.saveAreaName('Kitchen');
  expect(saveGroups).toHaveBeenCalledTimes(1);
  expect(editor.areaDialogOpen.value).toBe(true);
  expect(editor.areaError.value).toBe('Groups changed in another session.');
  expect(saveHome).not.toHaveBeenCalled();
});

test('retrying Home area creation after a Home save failure applies a changed group name', async () => {
  const accepted = ref<HomeLayout>({ version: 1, revision: 1, etag: 'one', blocks: [] });
  const groupsLayout = ref<DeviceGroupsLayout>({
    version: 1,
    revision: 0,
    etag: 'groups',
    groups: [],
    assignments: {},
  });
  const saveGroups = jest.fn<Promise<boolean>, [DeviceGroupsLayout]>().mockImplementation(async (proposal) => {
    groupsLayout.value = { ...proposal, revision: proposal.revision + 1 };
    return true;
  });
  const saveHome = jest
    .fn<Promise<boolean>, [HomeLayout]>()
    .mockResolvedValueOnce(false)
    .mockImplementationOnce(async (proposal) => {
      accepted.value = proposal;
      return true;
    });
  const editor = useHomeEditor(
    { layout: computed(() => accepted.value), save: saveHome },
    ref(false),
    { layout: groupsLayout, save: saveGroups, load: async () => true }
  );
  editor.createArea();
  await editor.saveAreaName('Study');
  expect(editor.areaDialogOpen.value).toBe(true);
  expect(groupsLayout.value.groups).toHaveLength(1);
  const groupId = groupsLayout.value.groups[0].id;

  await editor.saveAreaName('Office');
  expect(saveGroups).toHaveBeenCalledTimes(2);
  expect(groupsLayout.value.groups).toEqual([{ id: groupId, name: 'Office' }]);
  expect(saveHome.mock.calls[1][0].blocks[0]).toMatchObject({ name: 'Office', group_id: groupId });
  expect(editor.areaDialogOpen.value).toBe(false);
});

test('standalone deletion requires confirmation and keeps source data untouched', async () => {
  const { accepted, save, editor } = fixture();
  const card = accepted.value.blocks[0].cards[0];
  accepted.value.blocks.push({ id: 'standalone', kind: 'card', name: '', cards: [{ ...card, id: 'placed-light' }] });
  const standalone = accepted.value.blocks[2].cards[0];
  confirmation.mockResolvedValueOnce(false).mockResolvedValueOnce(true);
  await editor.removeStandaloneCard(standalone, 'Light');
  expect(save).not.toHaveBeenCalled();
  await editor.removeStandaloneCard(standalone, 'Light');
  expect(save.mock.calls[0][0].blocks.map((block) => block.id)).toEqual(['area', 'garden']);
  expect(accepted.value.blocks[0].cards[0]).toEqual(card);
});

test('placement dialog saves explicit size, preserves it on drag/move and clears it on standalone', async () => {
  const { accepted, save, editor } = fixture();
  save.mockResolvedValue(true);
  const card = accepted.value.blocks[0].cards[0];
  editor.openMoveCard(card);
  await editor.saveCardMove('area', true, 'featured');
  expect(save.mock.calls[0][0].blocks[0].cards[0].size).toBe('featured');
  expect(editor.cardToMove.value).toBeNull();

  accepted.value = save.mock.calls[0][0];
  editor.openMoveCard(accepted.value.blocks[0].cards[0]);
  await editor.saveCardMove('garden', true);
  expect(save.mock.calls[1][0].blocks[1].cards[0].size).toBe('featured');

  accepted.value = save.mock.calls[1][0];
  editor.openMoveCard(accepted.value.blocks[1].cards[0]);
  await editor.saveCardMove('garden', true, 'tall');
  expect(save.mock.calls[2][0].blocks[1].cards[0].size).toBe('tall');

  accepted.value = save.mock.calls[2][0];
  editor.openMoveCard(accepted.value.blocks[1].cards[0]);
  await editor.saveCardMove(null, true, 'tall');
  const standalone = save.mock.calls[3][0].blocks.at(-1)!;
  expect(standalone.kind).toBe('card');
  expect(standalone.cards[0]).not.toHaveProperty('size');
});
