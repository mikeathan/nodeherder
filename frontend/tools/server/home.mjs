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

function validFixtureLayout(layout) {
  if (layout?.version !== 1 || !Array.isArray(layout.blocks) || layout.blocks.length > 50) return false;
  const blockIds = new Set();
  const cardIds = new Set();
  const groupIds = new Set();
  for (const block of layout.blocks) {
    if (!validIdentifier(block?.id) || blockIds.has(block.id) || !['group', 'card'].includes(block.kind) || !Array.isArray(block.cards))
      return false;
    if (
      block.kind === 'card' &&
      (block.cards.length !== 1 || block.group_id !== undefined || hasGroupIcon(block.icon))
    )
      return false;
    if (block.kind === 'group' && block.group_id !== undefined && !validIdentifier(block.group_id)) return false;
    if (block.kind === 'group' && !validGroupIcon(block.icon)) return false;
    if (block.kind === 'group' && hasGroupIcon(block.icon) && !block.group_id) return false;
    if (block.kind === 'group') {
      const derivedGroupId = block.group_id || block.id;
      if (groupIds.has(derivedGroupId)) return false;
      groupIds.add(derivedGroupId);
    }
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
    const id = block.group_id || block.id;
    groups.push({ id, name: block.name, ...(block.icon ? { icon: block.icon } : {}) });
    for (const card of block.cards) {
      if (!card.device_id) continue;
      const set = deviceAreas.get(card.device_id) ?? new Set();
      set.add(id);
      deviceAreas.set(card.device_id, set);
    }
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

function syncHomeGroups(home, groups) {
  const byId = new Map(groups.groups.map((group) => [group.id, group]));
  let changed = false;
  const blocks = home.blocks.map((block) => {
    if (block.kind !== 'group') return block;
    let binding = block.group_id || '';
    if (!binding && byId.has(block.id)) binding = block.id;
    if (!binding) return block;
    const group = byId.get(binding);
    if (group) {
      if (block.group_id !== binding || block.name !== group.name || (block.icon ?? '') !== (group.icon ?? '')) {
        changed = true;
        const synced = { ...block, group_id: binding, name: group.name };
        if (group.icon) synced.icon = group.icon;
        else delete synced.icon;
        return synced;
      }
      return block;
    }
    if (block.group_id) {
      changed = true;
      const unbound = { ...block };
      delete unbound.group_id;
      delete unbound.icon;
      return unbound;
    }
    return block;
  });
  return { layout: changed ? { ...home, blocks } : home, changed };
}

function fail(response, status, code, message) {
  return response.status(status).json({ data: null, error: { code, message } });
}

/** Minimal device-only fixture endpoint. Integration/source/transaction acceptance is tested
 * against the real isolated Go hub, so this mock never becomes a second production owner. */
export function registerHomeRoutes(app, state) {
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
    const groups = currentGroups();
    const groupsById = new Map(groups.groups.map((group) => [group.id, group]));
    if (
      request.body.blocks.some(
        (block) => block.kind === 'group' && block.group_id !== undefined && !groupsById.has(block.group_id)
      )
    ) {
      return fail(response, 400, 'invalid_input', 'That device group no longer exists.');
    }
    const normalized = clone(request.body);
    for (const block of normalized.blocks) {
      if (block.kind === 'group' && block.group_id) {
        const group = groupsById.get(block.group_id);
        block.name = group.name;
        if (group.icon) block.icon = group.icon;
        else delete block.icon;
      }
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
    const home = current();
    const synced = syncHomeGroups(home, next);
    if (synced.changed) {
      accepted = clone({ ...synced.layout, revision: home.revision + 1, etag: '' });
      accepted.etag = layoutETag(accepted);
      state().config.hub.dashboardGroups = deviceAreaProjection(accepted);
    }
    acceptedGroups = next;
    return response.set('ETag', next.etag).json({ data: clone(next), error: null });
  });
}
