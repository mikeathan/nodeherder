import { createHash } from 'node:crypto';

const clone = (value) => JSON.parse(JSON.stringify(value));

function layoutETag(layout) {
  const hash = createHash('sha256')
    .update(JSON.stringify({ ...layout, etag: '' }))
    .digest('hex');
  return `"${hash}"`;
}

function legacyFixtureBlock(group, groupIndex) {
  const cards = [];
  for (const [deviceIndex, device] of Object.values(group.deviceGroup ?? {}).entries()) {
    for (const [exposeIndex, expose] of device.exposes.entries()) {
      cards.push({
        id: `mock-card-${groupIndex}-${deviceIndex}-${exposeIndex}`,
        kind: 'device',
        panel: true,
        device_id: device.deviceId,
        expose,
      });
    }
  }
  return { id: `mock-group-${groupIndex}`, kind: 'group', name: group.name, cards };
}

function migrateFixtureGroups(groups) {
  const ordered = Object.values(groups).sort(
    (left, right) => (left.order ?? Infinity) - (right.order ?? Infinity) || left.name.localeCompare(right.name)
  );
  const layout = { version: 1, revision: 0, etag: '', blocks: ordered.map(legacyFixtureBlock) };
  layout.etag = layoutETag(layout);
  return layout;
}

function validIdentifier(value) {
  return (
    typeof value === 'string' &&
    value.length > 0 &&
    Buffer.byteLength(value, 'utf8') <= 256 &&
    !/\p{Cc}/u.test(value)
  );
}

function hasGroupIcon(value) {
  return value !== undefined && value !== null && value !== '';
}

function validGroupIcon(value) {
  return !hasGroupIcon(value) || (typeof value === 'string' && /^[a-z][a-z0-9-]{0,31}$/.test(value));
}

const GROUP_ICON_TOKENS = new Set([
  'home', 'living', 'kitchen', 'bedroom', 'bathroom', 'garden',
  'office', 'garage', 'attic', 'utility', 'security', 'energy',
]);

function bootstrapGroupIcon(icon) {
  return GROUP_ICON_TOKENS.has(icon) ? icon : '';
}

function validFixtureLayout(layout) {
  if (layout?.version !== 1 || !Array.isArray(layout.blocks) || layout.blocks.length > 50) return false;
  const blockIds = new Set();
  const cardIds = new Set();
  for (const block of layout.blocks) {
    if (!validIdentifier(block?.id) || blockIds.has(block.id) || !['group', 'card'].includes(block.kind) || !Array.isArray(block.cards))
      return false;
    if (
      block.kind === 'card' &&
      (block.cards.length !== 1 || block.group_id !== undefined || hasGroupIcon(block.icon))
    )
      return false;
    if (block.kind === 'group' && block.group_id !== undefined && block.group_id !== null && block.group_id !== '' && !validIdentifier(block.group_id)) return false;
    if (block.kind === 'group' && !validGroupIcon(block.icon)) return false;
    blockIds.add(block.id);
    for (const card of block.cards) {
      if (!card?.id || cardIds.has(card.id)) return false;
      if (card.kind === 'presence_overview') {
        if (card.device_id || card.expose || card.instance_id || card.resource_id || card.service_id) return false;
      } else if (card.kind === 'observation') {
        // Whole-hub like the presence overview: it names no source, because the radar reads every
        // enrolled sensor. Without this branch the mock rejected the layout with a 400 that the
        // real backend no longer returns, so the tile silently failed to save.
        if (card.device_id || card.expose || card.instance_id || card.resource_id || card.service_id) return false;
      } else if (card.kind === 'presence') {
        if (!card.device_id) return false;
      } else if (card.kind !== 'device') return false;
      cardIds.add(card.id);
      if (cardIds.size > 500) return false;
    }
  }
  return true;
}

function deviceAreaProjection(layout) {
  const groups = Object.create(null);
  for (const block of layout.blocks) {
    if (block.kind !== 'group') continue;
    const group = { name: block.name, order: Object.keys(groups).length, deviceGroup: Object.create(null) };
    for (const card of block.cards) {
      if (!card.device_id) continue;
      const device = group.deviceGroup[card.device_id] ?? { deviceId: card.device_id, exposes: [] };
      if (!device.exposes.includes(card.expose)) device.exposes.push(card.expose);
      group.deviceGroup[card.device_id] = device;
    }
    groups[block.name] = group;
  }
  return groups;
}

function deriveGroups(home) {
  const groups = [];
  const deviceAreas = new Map();
  for (const block of home.blocks) {
    if (block.kind !== 'group') continue;
    const sectionDevices = new Set();
    for (const card of block.cards) {
      if (!card.device_id || sectionDevices.has(card.device_id)) continue;
      sectionDevices.add(card.device_id);
      const set = deviceAreas.get(card.device_id) ?? new Set();
      set.add(block.id);
      deviceAreas.set(card.device_id, set);
    }
    if (!sectionDevices.size) continue;
    const icon = bootstrapGroupIcon(block.icon);
    groups.push({ id: block.id, name: block.name, ...(icon ? { icon } : {}) });
  }
  const assignments = Object.create(null);
  for (const [deviceId, set] of deviceAreas) {
    if (set.size === 1) assignments[deviceId] = [...set][0];
  }
  return { version: 1, revision: 0, etag: '', groups, assignments };
}

function validGroups(groups) {
  if (
    groups?.version !== 1 ||
    !Array.isArray(groups.groups) ||
    groups.groups.length > 50 ||
    !groups.assignments ||
    typeof groups.assignments !== 'object' ||
    Array.isArray(groups.assignments) ||
    Object.keys(groups.assignments).length > 2000
  ) {
    return false;
  }
  const ids = new Set();
  const names = new Set();
  for (const group of groups.groups) {
    if (!group || !validIdentifier(group.id) || ids.has(group.id)) return false;
    if (typeof group.name !== 'string' || !group.name.trim() || group.name !== group.name.trim()) return false;
    if ([...group.name].length > 60 || /\p{Cc}/u.test(group.name)) return false;
    if (!validGroupIcon(group.icon)) return false;
    const key = group.name.toLowerCase();
    if (names.has(key)) return false;
    ids.add(group.id);
    names.add(key);
  }
  for (const [deviceId, groupId] of Object.entries(groups.assignments)) {
    if (!validIdentifier(deviceId) || !validIdentifier(groupId) || !ids.has(groupId)) return false;
  }
  return true;
}

function fail(response, status, code, message) {
  return response.status(status).json({ data: null, error: { code, message } });
}

/** Minimal device-only fixture endpoint. Integration/source/transaction acceptance is tested
 * against the real isolated Go hub, so this mock never becomes a second production owner. */
export function registerHomeRoutes(app, state) {
  const fixtureGroups = clone(state().config.hub.dashboardGroups);
  let accepted = null;
  let acceptedGroups = null;
  function current() {
    return accepted ? clone(accepted) : migrateFixtureGroups(state().config.hub.dashboardGroups);
  }
  function currentGroups() {
    return acceptedGroups ? clone(acceptedGroups) : deriveGroups(current());
  }

  /**
   * Forget any saved layout and fall back to the fixture.
   *
   * The mock is shared by every browser test in a run, so a test that saves a layout changes what
   * the next one sees. Tests used to restore by hand in a `finally`, which is easy to forget and,
   * being per test, silently wrong whenever one did. Exposed so the shared reset can put the whole
   * fixture back, which is what makes tests order-independent.
   *
   * Deliberately unauthenticated: it is a `__test` fixture route, and requiring a session would make
   * it unusable from a teardown that runs after the cookies are gone.
   */
  app.post('/api/__test/home/reset', (_request, response) => {
    accepted = null;
    acceptedGroups = null;
    state().config.hub.dashboardGroups = clone(fixtureGroups);
    const data = current();
    return response.set('ETag', data.etag).json({ data, error: null });
  });

  app.get('/api/home/layout', (request, response) => {
    response.set('Cache-Control', 'private, no-store');
    if (!request.cookies?.session) return fail(response, 401, 'unauthorized', 'Sign in to use Home.');
    const data = current();
    return response.set('ETag', data.etag).json({ data, error: null });
  });

  app.put('/api/home/layout', (request, response) => {
    response.set('Cache-Control', 'private, no-store');
    if (!request.cookies?.session) return fail(response, 401, 'unauthorized', 'Sign in to use Home.');
    const trustedOrigin = request.get('Origin') === 'http://localhost:4100';
    const requestMarker = request.get('X-NodeHerder-Request') === '1';
    if (!trustedOrigin || !requestMarker) return fail(response, 403, 'csrf_rejected', 'Use the configured fixture UI.');
    const previous = current();
    const expected = request.get('If-Match');
    if (!expected) return fail(response, 428, 'precondition_required', 'Reload Home.');
    if (expected !== previous.etag) return fail(response, 409, 'revision_conflict', 'Home changed. Reload the layout.');
    if (!validFixtureLayout(request.body)) return fail(response, 400, 'invalid_input', 'Invalid fixture layout.');
    // Mirror the backend: the first Home save materializes the Device-group bootstrap from the
    // pre-save Home layout so later Home curation cannot rewrite stored Device groups.
    if (!acceptedGroups) acceptedGroups = clone(deriveGroups(previous));
    const normalized = clone(request.body);
    for (const block of normalized.blocks) {
      if (block.kind === 'group') delete block.group_id;
    }
    accepted = clone({ ...normalized, revision: previous.revision + 1, etag: '' });
    accepted.etag = layoutETag(accepted);
    state().config.hub.dashboardGroups = deviceAreaProjection(accepted);
    return response.set('ETag', accepted.etag).json({ data: clone(accepted), error: null });
  });

  app.get('/api/groups', (request, response) => {
    response.set('Cache-Control', 'private, no-store');
    if (!request.cookies?.session) return fail(response, 401, 'unauthorized', 'Sign in to use Groups.');
    const data = currentGroups();
    data.etag = layoutETag(data);
    return response.set('ETag', data.etag).json({ data, error: null });
  });

  app.put('/api/groups', (request, response) => {
    response.set('Cache-Control', 'private, no-store');
    if (!request.cookies?.session) return fail(response, 401, 'unauthorized', 'Sign in to use Groups.');
    const trustedOrigin = request.get('Origin') === 'http://localhost:4100';
    const requestMarker = request.get('X-NodeHerder-Request') === '1';
    if (!trustedOrigin || !requestMarker) return fail(response, 403, 'csrf_rejected', 'Use the configured fixture UI.');
    const previous = currentGroups();
    previous.etag = layoutETag(previous);
    const expected = request.get('If-Match');
    if (!expected) return fail(response, 428, 'precondition_required', 'Reload Groups.');
    if (expected !== previous.etag) return fail(response, 409, 'revision_conflict', 'Groups changed. Reload them.');
    if (!validGroups(request.body)) return fail(response, 400, 'invalid_input', 'Invalid fixture groups.');
    const next = clone({ ...request.body, revision: previous.revision + 1, etag: '' });
    next.etag = layoutETag(next);
    acceptedGroups = next;
    return response.set('ETag', next.etag).json({ data: clone(next), error: null });
  });
}
