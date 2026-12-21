import {
  DEFAULT_MESH_VIEWPORT,
  MESH_MAX_ZOOM,
  MESH_MIN_ZOOM,
  WEAK_LINK_LQI,
  clampMeshViewport,
  clampMeshZoom,
  isWeakMeshLink,
  layoutMeshMap,
  meshMapErrorText,
  nodeDisplayName,
  nodeTypeLabel,
  panMeshViewport,
  shortNodeLabel,
  summarizeMeshMap,
  weakMeshLinks,
  zoomMeshViewport,
} from '@/domain/zigbee/mesh-map';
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
