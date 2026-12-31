import { computed, ref } from 'vue';
import { useHomeEditor } from '@/composables/home/useHomeEditor';
import { confirm } from '@/composables/useConfirm';
import type { HomeLayout } from '@/types/home';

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

test('failed section saves preserve accepted state and dialog; accepted saves close it', async () => {
  const { accepted, save, editor, editing } = fixture();
  editor.begin();
  expect(editing.value).toBe(true);
  editor.renameArea(accepted.value.blocks[0]);
  expect(editor.validateAreaName('Garden')).toBe('A section already has this name.');
  expect(editor.validateAreaName('Test Area 2')).toBeNull();
  await editor.saveAreaName('Lounge', 'services');
  expect(accepted.value.blocks[0].name).toBe('Test Area 2');
  expect(editor.areaDialogOpen.value).toBe(true);
  expect(save.mock.calls[0][0].blocks[0]).toMatchObject({ id: 'area', name: 'Lounge', icon: 'services' });
  save.mockResolvedValue(true);
  await editor.saveAreaName('Lounge', 'climate');
  expect(editor.areaDialogOpen.value).toBe(false);
  editor.finish();
  expect(editing.value).toBe(false);
});

test('new Home sections own name/icon and never require Device groups', async () => {
  const accepted = ref<HomeLayout>({ version: 1, revision: 1, etag: 'one', blocks: [] });
  const saveHome = jest.fn<Promise<boolean>, [HomeLayout]>().mockImplementation(async (proposal) => {
    accepted.value = proposal;
    return true;
  });
  const editor = useHomeEditor({ layout: computed(() => accepted.value), save: saveHome }, ref(false));
  editor.createArea();
  await editor.saveAreaName('Services', 'services');
  const created = accepted.value.blocks[0];
  expect(created).toMatchObject({ kind: 'group', name: 'Services', icon: 'services' });
  expect(created).not.toHaveProperty('group_id');
  expect(saveHome).toHaveBeenCalledTimes(1);

  editor.renameArea(created);
  await editor.saveAreaName('Home services', 'home');
  expect(accepted.value.blocks[0]).toMatchObject({ name: 'Home services' });
  expect(accepted.value.blocks[0]).not.toHaveProperty('icon');
  expect(saveHome).toHaveBeenCalledTimes(2);

  confirmation.mockResolvedValueOnce(true);
  await editor.removeArea(accepted.value.blocks[0]);
  expect(accepted.value.blocks).toHaveLength(0);
  expect(confirmation).toHaveBeenCalledWith(
    expect.objectContaining({
      title: 'Delete Home services?',
      confirmLabel: 'Delete section',
      message: expect.stringContaining('device groups are kept'),
    })
  );
});

test('retrying a failed section creation keeps the dialog open and applies the latest input', async () => {
  const accepted = ref<HomeLayout>({ version: 1, revision: 1, etag: 'one', blocks: [] });
  const saveHome = jest
    .fn<Promise<boolean>, [HomeLayout]>()
    .mockResolvedValueOnce(false)
    .mockImplementationOnce(async (proposal) => {
      accepted.value = proposal;
      return true;
    });
  const editor = useHomeEditor({ layout: computed(() => accepted.value), save: saveHome }, ref(false));
  editor.createArea();
  await editor.saveAreaName('Study', 'office');
  expect(editor.areaDialogOpen.value).toBe(true);
  expect(accepted.value.blocks).toHaveLength(0);
  await editor.saveAreaName('Office', 'office');
  expect(saveHome.mock.calls[1][0].blocks[0]).toMatchObject({ name: 'Office', icon: 'office' });
  expect(editor.areaDialogOpen.value).toBe(false);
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
