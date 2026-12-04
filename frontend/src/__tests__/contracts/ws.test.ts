import { describe, expect, test } from '@jest/globals';
import { MAX_CORRELATION_ID_LENGTH, parseCorrelationId } from '@/contracts/ws';

// Spec 076: reply correlation ids are opaque, bounded and never control characters.
describe('ws correlation contract', () => {
  test('accepts bounded printable ids', () => {
    expect(parseCorrelationId('req-metrics-1')).toBe('req-metrics-1');
    expect(parseCorrelationId('00000000-0000-0000-0000-000000000001')).toBe('00000000-0000-0000-0000-000000000001');
    expect(parseCorrelationId('a'.repeat(MAX_CORRELATION_ID_LENGTH))).toHaveLength(MAX_CORRELATION_ID_LENGTH);
  });

  test('rejects absent, non-string, oversized and control-character ids', () => {
    expect(parseCorrelationId(undefined)).toBeNull();
    expect(parseCorrelationId(42)).toBeNull();
    expect(parseCorrelationId('')).toBeNull();
    expect(parseCorrelationId('a'.repeat(MAX_CORRELATION_ID_LENGTH + 1))).toBeNull();
    expect(parseCorrelationId('req\n1')).toBeNull();
    expect(parseCorrelationId('req\u00001')).toBeNull();
    expect(parseCorrelationId('req\u007f1')).toBeNull();
  });
});
