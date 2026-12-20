import type { ActionContext, Module } from 'vuex';
import type { RootState } from '@/store/state';
import type { DeviceGroupsLayout } from '@/types/groups';
import { groupsApi } from '@/services/groups';

/** Accepted group allocation only; dialogs own local drafts and source values stay elsewhere. */
export interface GroupsState {
  layout: DeviceGroupsLayout | null;
  generation: number;
  reads: number;
  /** Incremented on write start/completion so stale reads cannot publish over saves. */
  writes: number;
}

interface GroupsRequest {
  generation: number;
  sequence: number;
  writes: number;
}
type GroupsContext = ActionContext<GroupsState, RootState>;

function beginRequest({ state, commit }: GroupsContext, write = false): GroupsRequest {
  commit(write ? 'beginWrite' : 'beginRead');
  return { generation: state.generation, sequence: state.reads, writes: state.writes };
}

function publishRead({ state, commit }: GroupsContext, request: GroupsRequest, signal: AbortSignal, layout: DeviceGroupsLayout) {
  const currentSession = request.generation === state.generation;
  const latestRequest = request.sequence === state.reads;
  const noWriteRaced = request.writes === state.writes;
  if (signal.aborted || !currentSession || !latestRequest || !noWriteRaced) return;
  commit('accepted', layout);
}

function publishWrite({ state, commit }: GroupsContext, request: GroupsRequest, signal: AbortSignal, layout: DeviceGroupsLayout) {
  if (signal.aborted || request.generation !== state.generation || request.writes !== state.writes) return;
  commit('acceptedWrite', layout);
}

/** Session-owned groups layout with generation/read/write fences against late replies. */
export const GroupsModule: Module<GroupsState, RootState> = {
  namespaced: true,
  state: () => ({ layout: null, generation: 0, reads: 0, writes: 0 }),
  mutations: {
    /** Clear private state and invalidate outstanding replies at logout/session change. */
    clear(state) {
      state.layout = null;
      state.generation++;
      state.reads++;
      state.writes++;
    },
    /** Reserve the next accepted read sequence before starting network work. */
    beginRead(state) {
      state.reads++;
    },
    /** Mark a write in flight so reads started on either side cannot publish stale state. */
    beginWrite(state) {
      state.reads++;
      state.writes++;
    },
    /** Publish one accepted read DTO; components create proposals instead of mutating it. */
    accepted(state, layout: DeviceGroupsLayout) {
      state.layout = layout;
    },
    /** Publish an accepted save and invalidate any read that overlapped the write. */
    acceptedWrite(state, layout: DeviceGroupsLayout) {
      state.layout = layout;
      state.writes++;
    },
  },
  actions: {
    /** Load the accepted group allocation with the caller's signal and session/read/write fences. */
    async read(context, signal: AbortSignal) {
      const request = beginRequest(context);
      const layout = await groupsApi.read(signal);
      publishRead(context, request, signal, layout);
      return layout;
    },
    /** Persist one revision-fenced proposal; writes stay authoritative over overlapping reads. */
    async save(context, { proposal, signal }: { proposal: DeviceGroupsLayout; signal: AbortSignal }) {
      const request = beginRequest(context, true);
      const layout = await groupsApi.save(proposal, signal);
      publishWrite(context, request, signal, layout);
      return layout;
    },
  },
};
