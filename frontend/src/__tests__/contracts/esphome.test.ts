import { describe, expect, test } from '@jest/globals';
import { parseESPHomeEnrollments } from '@/contracts/esphome';

describe('ESPHome enrollment wire contract', () => {
  test('every real connection status survives ingress', () => {
    // The hub's constants are connecting/online/offline; dropping "connecting" at ingress made a
    // device that was actively connecting render as "Not reported".
    const [connecting, online, offline] = parseESPHomeEnrollments({
      data: [
        { id: 'a', address: '192.168.1.2', port: 6053, status: 'connecting' },
        { id: 'b', address: '192.168.1.3', port: 6053, status: 'online' },
        { id: 'c', address: '192.168.1.4', port: 6053, status: 'offline' },
      ],
      error: null,
    });
    expect(connecting.status).toBe('connecting');
    expect(online.status).toBe('online');
    expect(offline.status).toBe('offline');
  });

  test('an unrecognised status is dropped rather than rendered as backend text', () => {
    const [enrollment] = parseESPHomeEnrollments({
      data: [{ id: 'a', address: '192.168.1.2', port: 6053, status: 'something-new', reconnections: -1 }],
      error: null,
    });
    expect(enrollment.status).toBeUndefined();
    expect(enrollment.reconnections).toBeUndefined();
  });

  test('ignored unknown-frame counts are parsed defensively', () => {
    const [withSkipped, invalid, fractional] = parseESPHomeEnrollments({
      data: [
        { id: 'a', address: '192.168.1.2', port: 6053, skippedMessages: 3, reconnections: 2 },
        { id: 'b', address: '192.168.1.3', port: 6053, skippedMessages: -2 },
        { id: 'c', address: '192.168.1.4', port: 6053, skippedMessages: 1.5, reconnections: 1.5 },
      ],
      error: null,
    });
    expect(withSkipped.skippedMessages).toBe(3);
    expect(withSkipped.reconnections).toBe(2);
    expect(invalid.skippedMessages).toBeUndefined();
    expect(fractional.skippedMessages).toBeUndefined();
    expect(fractional.reconnections).toBeUndefined();
  });
});
