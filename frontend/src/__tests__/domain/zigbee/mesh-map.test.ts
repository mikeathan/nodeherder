import {
  DEFAULT_MESH_VIEWPORT,
  MESH_MAX_ZOOM,
  MESH_MIN_ZOOM,
  WEAK_LINK_LQI,
  clampMeshViewport,
  clampMeshZoom,
  isWeakMeshLink,
  layoutMeshMap,
  meshConnectionKey,
  meshConnections,
  meshMapErrorText,
  meshNeighborIds,
  nodeDisplayName,
  nodeTypeLabel,
  panMeshViewport,
  placeMeshLabels,
  shortNodeLabel,
  summarizeMeshMap,
  weakMeshLinks,
  zoomMeshViewport,
} from '@/domain/zigbee/mesh-map';
import type { MeshLayout } from '@/domain/zigbee/mesh-map';
import type { ZigbeeMap } from '@/types/zigbee-network-map';

function fixture(): ZigbeeMap {
  return {
    nodes: [
      { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: '', manufacturer: '' },
      { id: '0x0000000000000001', networkAddress: 1, type: 'router', friendlyName: 'Router A', model: '', manufacturer: '' },
      { id: '0x0000000000000002', networkAddress: 2, type: 'router', friendlyName: 'Router B', model: '', manufacturer: '' },
      { id: '0x0000000000000003', networkAddress: 3, type: 'end_device', friendlyName: '', model: '', manufacturer: '' },
      { id: '0x0000000000000004', networkAddress: 4, type: 'unknown', friendlyName: 'Mystery', model: '', manufacturer: '' },
    ],
    links: [
      { source: '0x0000000000000000', target: '0x0000000000000001', lqi: 200 },
      { source: '0x0000000000000001', target: '0x0000000000000002', lqi: 120 },
      { source: '0x0000000000000002', target: '0x0000000000000003', lqi: 40 },
    ],
  };
}

test('summarizes nodes, links, weak links and unlinked nodes', () => {
  expect(summarizeMeshMap(null)).toEqual({
    nodeCount: 0,
    linkCount: 0,
    coordinatorCount: 0,
    routerCount: 0,
    endDeviceCount: 0,
    unknownCount: 0,
    weakLinkCount: 0,
    unlinkedCount: 0,
  });
  expect(summarizeMeshMap(fixture())).toEqual({
    nodeCount: 5,
    linkCount: 3,
    coordinatorCount: 1,
    routerCount: 2,
    endDeviceCount: 1,
    unknownCount: 1,
    weakLinkCount: 1,
    unlinkedCount: 1,
  });
});

test('weak links are ordered lowest LQI first and use the shared threshold', () => {
  expect(WEAK_LINK_LQI).toBe(50);
  expect(isWeakMeshLink({ lqi: 49 })).toBe(true);
  expect(isWeakMeshLink({ lqi: 50 })).toBe(false);
  const weak = weakMeshLinks(fixture());
  expect(weak).toHaveLength(1);
  expect(weak[0]).toMatchObject({ lqi: 40, target: { id: '0x0000000000000003' } });
  expect(weakMeshLinks(null)).toEqual([]);
});

test('labels and error text stay bounded and useful', () => {
  expect(nodeDisplayName({ friendlyName: '  ', id: '0xabc' })).toBe('0xabc');
  expect(nodeDisplayName({ friendlyName: ' Hall ', id: '0xabc' })).toBe('Hall');
  expect(nodeTypeLabel('end_device')).toBe('End device');
  expect(meshMapErrorText('timeout')).toContain('did not answer');
  expect(meshMapErrorText('mqtt_unavailable')).toContain('MQTT');
  expect(meshMapErrorText('unknown_thing')).toBe('The network map request failed. Try again.');
  expect(shortNodeLabel({ friendlyName: '😀'.repeat(20), id: '0xabc' })).toBe(`${'😀'.repeat(17)}…`);
  expect(shortNodeLabel({ friendlyName: 'Short 😀', id: '0xabc' })).toBe('Short 😀');
});

test('layout places coordinator at center, follows BFS depth and is deterministic', () => {
  const map = fixture();
  const first = layoutMeshMap(map);
  const second = layoutMeshMap({ ...map, nodes: [...map.nodes].reverse() });
  expect(first).toEqual(second);
  const byId = new Map(first.nodes.map((node) => [node.id, node]));
  expect(byId.get('0x0000000000000000')).toMatchObject({ x: 500, y: 350, depth: 0 });
  expect(byId.get('0x0000000000000001')).toMatchObject({ depth: 1 });
  expect(byId.get('0x0000000000000002')).toMatchObject({ depth: 2 });
  expect(byId.get('0x0000000000000003')).toMatchObject({ depth: 3 });
  // Unlinked mystery node gets an outer depth rather than overlapping the center.
  expect(byId.get('0x0000000000000004')).toMatchObject({ depth: 4, linked: false });
  expect(first.links).toHaveLength(3);
  expect(first.links[2]).toMatchObject({ lqi: 40, weak: true });
  for (const node of first.nodes) {
    expect(node.x).toBeGreaterThanOrEqual(0);
    expect(node.x).toBeLessThanOrEqual(first.width);
    expect(node.y).toBeGreaterThanOrEqual(0);
    expect(node.y).toBeLessThanOrEqual(first.height);
  }
});

test('many disconnected nodes receive unique coordinates on the outer ring', () => {
  const nodes = Array.from({ length: 24 }, (_, index) => ({
    id: `0x${(index + 1).toString(16).padStart(4, '0')}`,
    networkAddress: index + 1,
    type: 'end_device' as const,
    friendlyName: `Isolated ${String(index + 1).padStart(2, '0')}`,
    model: '',
    manufacturer: '',
  }));
  const layout = layoutMeshMap({ nodes, links: [] });
  const positions = new Set(layout.nodes.map((node) => `${node.x},${node.y}`));
  expect(positions.size).toBe(nodes.length);
  expect(layout.nodes.every((node) => node.depth >= 0 && !node.linked)).toBe(true);
});

test('many coordinator nodes receive unique coordinates instead of colliding at the center', () => {
  const nodes = Array.from({ length: 300 }, (_, index) => ({
    id: `0x${(index + 1).toString(16).padStart(4, '0')}`,
    networkAddress: index,
    type: 'coordinator' as const,
    friendlyName: `Coordinator ${String(index + 1).padStart(3, '0')}`,
    model: '',
    manufacturer: '',
  }));
  const layout = layoutMeshMap({ nodes, links: [] });
  expect(new Set(layout.nodes.map((node) => `${node.x},${node.y}`)).size).toBe(nodes.length);
  expect(layout.nodes.every((node) => node.depth === 0)).toBe(true);
});

test('viewport zoom is bounded and keeps the focus point anchored', () => {
  expect(DEFAULT_MESH_VIEWPORT).toEqual({ zoom: 1, x: 0, y: 0 });
  expect(MESH_MIN_ZOOM).toBeLessThan(MESH_MAX_ZOOM);
  expect(clampMeshZoom(0.1)).toBe(MESH_MIN_ZOOM);
  expect(clampMeshZoom(99)).toBe(MESH_MAX_ZOOM);
  expect(clampMeshZoom(Number.NaN)).toBe(DEFAULT_MESH_VIEWPORT.zoom);

  const zoomed = zoomMeshViewport(DEFAULT_MESH_VIEWPORT, 2, { x: 600, y: 350 }, 1000, 700);
  expect(zoomed).toEqual({ zoom: 2, x: -600, y: -350 });
  // The same layout point under the focus stays fixed when zooming back out.
  expect(zoomMeshViewport(zoomed, 1, { x: 600, y: 350 }, 1000, 700)).toEqual(DEFAULT_MESH_VIEWPORT);
});

test('viewport pan clamps to map edges and stays centred when zoomed out', () => {
  const zoomed = { zoom: 2, x: 0, y: 0 };
  expect(panMeshViewport(zoomed, -400, -500, 1000, 700)).toEqual({ zoom: 2, x: -400, y: -500 });
  expect(panMeshViewport(zoomed, 100, 100, 1000, 700)).toEqual(zoomed);
  expect(panMeshViewport(zoomed, -5000, -5000, 1000, 700)).toEqual({ zoom: 2, x: -1000, y: -700 });
  expect(clampMeshViewport({ zoom: 0.5, x: -999, y: 999 }, 1000, 700)).toEqual({ zoom: 0.5, x: 250, y: 175 });
});

test('layout falls back to a highest-degree root without a coordinator', () => {
  const map = fixture();
  const withoutCoordinator = {
    nodes: map.nodes.filter((node) => node.type !== 'coordinator'),
    links: [
      { source: '0x0000000000000001', target: '0x0000000000000002', lqi: 120 },
      { source: '0x0000000000000001', target: '0x0000000000000003', lqi: 90 },
    ],
  };
  const layout = layoutMeshMap(withoutCoordinator);
  const center = layout.nodes.filter((node) => node.depth === 0).map((node) => node.id);
  expect(center).toEqual(['0x0000000000000001']);
  expect(layout.links.every((link) => link.source.id !== link.target.id)).toBe(true);
});

function reciprocalMap(): ZigbeeMap {
  return {
    nodes: [
      { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: '', manufacturer: '' },
      { id: '0x0000000000000001', networkAddress: 1, type: 'router', friendlyName: 'Router A', model: '', manufacturer: '' },
      { id: '0x0000000000000002', networkAddress: 2, type: 'end_device', friendlyName: 'Kitchen temperature sensor', model: '', manufacturer: '' },
    ],
    links: [
      { source: '0x0000000000000001', target: '0x0000000000000002', lqi: 38 },
      { source: '0x0000000000000002', target: '0x0000000000000001', lqi: 160 },
      { source: '0x0000000000000000', target: '0x0000000000000001', lqi: 200 },
      { source: '0x0000000000000001', target: '0x0000000000000000', lqi: 190 },
    ],
  };
}

test('reciprocal and duplicate link records are grouped into one deterministic connection', () => {
  const map = reciprocalMap();
  expect(meshConnectionKey(map.nodes[0].id, map.nodes[1].id)).toBe(
    meshConnectionKey(map.nodes[1].id, map.nodes[0].id)
  );
  const connections = meshConnections(map);
  expect(connections).toHaveLength(2);
  const kitchen = connections.find((connection) => connection.source.id === '0x0000000000000001' && connection.target.id === '0x0000000000000002');
  expect(kitchen).toMatchObject({ lqi: 38, maxLqi: 160, weak: true });
  expect(kitchen?.directions.map((direction) => direction.lqi)).toEqual([38, 160]);
  expect(connections).toEqual(meshConnections({ ...map, nodes: [...map.nodes].reverse(), links: [...map.links].reverse() }));
  expect(summarizeMeshMap(map)).toMatchObject({ nodeCount: 3, linkCount: 2, weakLinkCount: 1 });
  const weak = weakMeshLinks(map);
  expect(weak).toHaveLength(1);
  expect(weak[0]).toMatchObject({ lqi: 38, maxLqi: 160 });
  expect(weak[0].directions).toHaveLength(2);
  expect(layoutMeshMap(map).links).toHaveLength(2);
});

test('layout places a leaf near its strongest backbone parent and groups isolated nodes outward', () => {
  const map: ZigbeeMap = {
    nodes: [
      { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: '', manufacturer: '' },
      { id: '0x0000000000000001', networkAddress: 1, type: 'router', friendlyName: 'Hall router', model: '', manufacturer: '' },
      { id: '0x0000000000000002', networkAddress: 2, type: 'router', friendlyName: 'Attic router', model: '', manufacturer: '' },
      { id: '0x0000000000000003', networkAddress: 3, type: 'end_device', friendlyName: 'Attic temperature', model: '', manufacturer: '' },
      { id: '0x0000000000000004', networkAddress: 4, type: 'unknown', friendlyName: 'Loose sensor', model: '', manufacturer: '' },
    ],
    links: [
      { source: '0x0000000000000000', target: '0x0000000000000001', lqi: 190 },
      { source: '0x0000000000000000', target: '0x0000000000000002', lqi: 180 },
      { source: '0x0000000000000003', target: '0x0000000000000001', lqi: 210 },
      { source: '0x0000000000000003', target: '0x0000000000000002', lqi: 25 },
    ],
  };
  const layout = layoutMeshMap(map);
  const byId = new Map(layout.nodes.map((node) => [node.id, node]));
  const coord = byId.get('0x0000000000000000')!;
  const hall = byId.get('0x0000000000000001')!;
  const attic = byId.get('0x0000000000000002')!;
  const leaf = byId.get('0x0000000000000003')!;
  const isolated = byId.get('0x0000000000000004')!;
  expect(coord).toMatchObject({ x: 500, y: 350, depth: 0 });
  expect(Math.hypot(leaf.x - hall.x, leaf.y - hall.y)).toBeLessThan(
    Math.hypot(leaf.x - attic.x, leaf.y - attic.y)
  );
  const normalizedRadius = (node: { x: number; y: number }) =>
    Math.hypot((node.x - coord.x) / 390, (node.y - coord.y) / 270);
  expect(normalizedRadius(isolated)).toBeGreaterThan(normalizedRadius(leaf));
  expect(layout).toEqual(layoutMeshMap({ ...map, nodes: [...map.nodes].reverse(), links: [...map.links].reverse() }));
});

test('labels avoid collisions in the overview, prioritize focused nodes and keep focused names', () => {
  const map = reciprocalMap();
  const layout = layoutMeshMap(map);
  const overview = placeMeshLabels(layout);
  expect(overview).toHaveLength(3);
  expect(overview.filter((label) => label.visible).length).toBeGreaterThanOrEqual(1);
  expect(overview.find((label) => label.id === '0x0000000000000002')?.text).toBe('Kitchen temperature sen…');

  const selectedId = '0x0000000000000002';
  const neighbors = meshNeighborIds(layout, selectedId);
  expect(neighbors).toEqual(['0x0000000000000001']);
  const focused = placeMeshLabels(layout, { selectedId, neighborIds: neighbors });
  expect(focused.find((label) => label.id === selectedId)).toMatchObject({
    visible: true,
    focused: true,
    text: 'Kitchen temperature sensor',
  });
  expect(focused.find((label) => label.id === '0x0000000000000001')).toMatchObject({ visible: true, focused: true });
  expect(focused.find((label) => label.id === '0x0000000000000000')).toMatchObject({ visible: false, focused: false });
});

test('label placement hides colliding overview labels and always reveals selected long names', () => {
  const longName = 'Kitchen temperature sensor with a very long descriptive household name over fifty characters';
  const stackedNodes = Array.from({ length: 5 }, (_, index) => ({
    id: `0x000000000000000${index}`,
    node: {
      id: `0x000000000000000${index}`,
      networkAddress: index,
      type: index === 0 ? ('coordinator' as const) : ('router' as const),
      friendlyName: index === 2 ? longName : `Stacked label ${index}`,
      model: '',
      manufacturer: '',
    },
    x: 500,
    y: 350,
    depth: 0,
    linked: false,
  }));
  const stacked: MeshLayout = { width: 1000, height: 700, nodes: stackedNodes, links: [] };
  const overview = placeMeshLabels(stacked);
  expect(overview.find((label) => label.id === stackedNodes[0].id)?.visible).toBe(true);
  expect(overview.filter((label) => label.visible)).toHaveLength(4);
  expect(overview.filter((label) => !label.visible)).toHaveLength(1);
  expect(placeMeshLabels(stacked)).toEqual(overview);

  const selectedId = stackedNodes[2].id;
  const focused = placeMeshLabels(stacked, { selectedId, neighborIds: [stackedNodes[0].id] });
  expect(focused.find((label) => label.id === selectedId)).toMatchObject({ visible: true, focused: true, text: longName });
  expect(focused.find((label) => label.id === stackedNodes[0].id)).toMatchObject({ visible: true, focused: true });
  expect(focused.filter((label) => label.visible)).toHaveLength(2);
});

test('routers outside the coordinator component are grouped on the isolated ring', () => {
  const map: ZigbeeMap = {
    nodes: [
      { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: '', manufacturer: '' },
      { id: '0x0000000000000001', networkAddress: 1, type: 'router', friendlyName: 'Linked router A', model: '', manufacturer: '' },
      { id: '0x0000000000000002', networkAddress: 2, type: 'router', friendlyName: 'Linked router B', model: '', manufacturer: '' },
      { id: '0x0000000000000003', networkAddress: 3, type: 'router', friendlyName: 'Isolated router', model: '', manufacturer: '' },
      { id: '0x0000000000000004', networkAddress: 4, type: 'router', friendlyName: 'Disconnected router', model: '', manufacturer: '' },
    ],
    links: [
      { source: '0x0000000000000000', target: '0x0000000000000001', lqi: 180 },
      { source: '0x0000000000000001', target: '0x0000000000000002', lqi: 150 },
    ],
  };
  const layout = layoutMeshMap(map);
  const byId = new Map(layout.nodes.map((node) => [node.id, node]));
  const linkedB = byId.get('0x0000000000000002')!;
  const isolated = byId.get('0x0000000000000003')!;
  const disconnected = byId.get('0x0000000000000004')!;
  const normalizedRadius = (node: { x: number; y: number }) => Math.hypot((node.x - 500) / 390, (node.y - 350) / 270);
  expect(normalizedRadius(isolated)).toBeGreaterThan(normalizedRadius(linkedB));
  expect(normalizedRadius(disconnected)).toBeGreaterThan(normalizedRadius(linkedB));
  expect(isolated).not.toMatchObject({ x: disconnected.x, y: disconnected.y });
  expect(layout).toEqual(layoutMeshMap({ ...map, nodes: [...map.nodes].reverse(), links: [...map.links].reverse() }));
});

test('dense single-coordinator leaves receive unique in-bounds deterministic positions', () => {
  const leaves = Array.from({ length: 80 }, (_, index) => ({
    id: `0x00000000000001${index.toString(16).padStart(2, '0')}`,
    networkAddress: index + 10,
    type: 'end_device' as const,
    friendlyName: `Dense leaf ${String(index).padStart(2, '0')}`,
    model: '',
    manufacturer: '',
  }));
  const map: ZigbeeMap = {
    nodes: [
      { id: '0x0000000000000000', networkAddress: 0, type: 'coordinator', friendlyName: 'Coordinator', model: '', manufacturer: '' },
      { id: '0x0000000000000001', networkAddress: 1, type: 'router', friendlyName: 'Central router', model: '', manufacturer: '' },
      ...leaves,
    ],
    links: [
      { source: '0x0000000000000000', target: '0x0000000000000001', lqi: 200 },
      ...leaves.map((leaf) => ({ source: '0x0000000000000001', target: leaf.id, lqi: 120 })),
    ],
  };
  const layout = layoutMeshMap(map);
  expect(new Set(layout.nodes.map((node) => `${node.x},${node.y}`)).size).toBe(layout.nodes.length);
  expect(layout.nodes.every((node) => node.x >= 0 && node.x <= layout.width && node.y >= 0 && node.y <= layout.height)).toBe(true);
  expect(layout).toEqual(layoutMeshMap({ ...map, nodes: [...map.nodes].reverse(), links: [...map.links].reverse() }));
});
