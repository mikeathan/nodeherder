import { createStore } from 'vuex';
import { GroupsModule, type GroupsState } from '@/store/modules/groups';
import { groupsApi, GroupsError } from '@/services/groups';
import type { DeviceGroupsLayout } from '@/types/groups';

const layout = (revision: number): DeviceGroupsLayout => ({
  version: 1,
  revision,
  etag: `"${revision}"`,
  groups: [],
  assignments: {},
});
const fixture = () => createStore({ modules: { groups: GroupsModule } });
const state = (store: ReturnType<typeof fixture>) => (store.state as { groups: GroupsState }).groups;

afterEach(() => jest.restoreAllMocks());

test('late group replies cannot replace accepted or cleared state', async () => {
  const store = fixture();
  let finish!: (value: DeviceGroupsLayout) => void;
  jest.spyOn(groupsApi, 'read').mockImplementation(
    () =>
      new Promise((resolve) => {
        finish = resolve;
      })
  );
  const pending = store.dispatch('groups/read', new AbortController().signal);
  store.commit('groups/clear');
  finish(layout(1));
  await pending;
  expect(state(store).layout).toBeNull();
});

test('a stale group read cannot overwrite a concurrent accepted save', async () => {
  const store = fixture();
  let finishSave!: (value: DeviceGroupsLayout) => void;
  let finishRead!: (value: DeviceGroupsLayout) => void;
  jest.spyOn(groupsApi, 'save').mockImplementation(
    () =>
      new Promise((resolve) => {
        finishSave = resolve;
      })
  );
  jest.spyOn(groupsApi, 'read').mockImplementation(
    () =>
      new Promise((resolve) => {
        finishRead = resolve;
      })
  );
  const save = store.dispatch('groups/save', {
    proposal: layout(1),
    signal: new AbortController().signal,
  });
  const read = store.dispatch('groups/read', new AbortController().signal);
  finishSave(layout(2));
  await save;
  finishRead(layout(1));
  await read;
  expect(state(store).layout).toEqual(layout(2));
});

test('group conflict preserves accepted layout and rejects without retry', async () => {
  const store = fixture();
  store.commit('groups/accepted', layout(1));
  const save = jest
    .spyOn(groupsApi, 'save')
    .mockRejectedValue(new GroupsError({ code: 'revision_conflict', message: 'Reload groups.' }, 409));
  await expect(
    store.dispatch('groups/save', { proposal: layout(1), signal: new AbortController().signal })
  ).rejects.toBeInstanceOf(GroupsError);
  expect(state(store).layout).toEqual(layout(1));
  expect(save).toHaveBeenCalledTimes(1);
});
