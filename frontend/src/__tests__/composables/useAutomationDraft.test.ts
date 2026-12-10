import { store } from '@/store';
import { useAutomationDraft } from '@/composables/useAutomationDraft';
import { Automation } from '@/types/automation.type';
import { captureWsFrames } from '../helpers/ws-capture';

let capture: ReturnType<typeof captureWsFrames>;

const orphan: Automation = {
  id: 'old',
  type: 'device',
  friendlyname: 'Orphaned dial',
  description: '',
  enabled: true,
  schedules: [],
  triggers: [],
  status: 'missing-device',
  issue: 'Source device old is not in the bridge inventory.',
};

beforeEach(() => {
  store.commit('automations/clear');
  store.dispatch('automations/init', []);
  capture = captureWsFrames();
});

afterEach(() => {
  store.dispatch('ws/disconnect');
  store.commit('automations/clear');
  capture.restore();
});

test('keeps a chosen replacement source across inventory broadcasts', async () => {
  await store.dispatch('automations/init', [orphan]);
  const draft = useAutomationDraft(() => 'old');
  expect(draft.draft.value?.id).toBe('old');

  draft.draft.value!.id = 'new';
  draft.draft.value!.enabled = false;
  await store.dispatch('automations/init', [{ ...orphan, issue: 'updated reason' }]);

  expect(draft.draft.value?.id).toBe('new');
  expect(draft.draft.value?.enabled).toBe(false);
  expect(draft.sourceChanged.value).toBe(true);
});

test('delete after a source change still targets the stored orphan id', async () => {
  await store.dispatch('automations/init', [orphan]);
  const draft = useAutomationDraft(() => 'old');
  draft.draft.value!.id = 'new';
  draft.remove();
  expect(capture.frames.at(-1)?.type).toBe('deleteAutomation');
  expect(capture.frames.at(-1)?.payload).toEqual({ id: 'old' });
});
