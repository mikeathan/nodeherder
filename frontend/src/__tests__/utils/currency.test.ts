import { formatCurrency } from '@/utils/currency';

test('formats known currencies in major units and preserves a missing placeholder', () => {
  expect(formatCurrency(12.345, 'GBP')).toContain('12.35');
  expect(formatCurrency(0.3211, 'GBP', { digits: 4 })).toContain('0.3211');
  expect(formatCurrency(null, 'GBP')).toBe('—');
  expect(formatCurrency(Number.NaN, 'GBP', { missing: 'n/a' })).toBe('n/a');
});

test('formats well-formed exotic codes and falls back for malformed codes', () => {
  expect(formatCurrency(4.5, 'zzz')).toMatch(/^ZZZ[\s\u00a0]4\.50$/);
  expect(formatCurrency(4.5, '12')).toBe('12 4.50');
  expect(formatCurrency(4.5, '')).toBe('4.50');
});
