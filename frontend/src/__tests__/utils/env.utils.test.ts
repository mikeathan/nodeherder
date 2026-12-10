import { describe, expect, test } from '@jest/globals';
import { resolveWebSocketUrl } from '@/utils/env.utils';

describe('resolveWebSocketUrl', () => {
  test('keeps an explicit URL', () => {
    expect(resolveWebSocketUrl('ws://hub.example:4110/ws', { protocol: 'https:', host: 'ui.example' }))
      .toBe('ws://hub.example:4110/ws');
  });

  test('derives wss from an HTTPS page', () => {
    expect(resolveWebSocketUrl('', { protocol: 'https:', host: 'nodeherder.home' }))
      .toBe('wss://nodeherder.home/ws');
  });

  test('derives ws from an HTTP page', () => {
    expect(resolveWebSocketUrl('  ', { protocol: 'http:', host: 'nodeherder.local' }))
      .toBe('ws://nodeherder.local/ws');
  });

  test('requires a browser location when no URL is configured', () => {
    expect(() => resolveWebSocketUrl('')).toThrow('VITE_WS_BASE_URL');
  });
});
