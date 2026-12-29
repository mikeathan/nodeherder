import { parseFirmwareSummary } from '@/contracts/firmware';

function fixture(overrides: Record<string, unknown> = {}) {
  return {
    version: 1,
    otaSupported: true,
    manufacturer: 'IKEA',
    model: 'TRADFRI bulb',
    state: 'available',
    installedVersion: '2.3.093',
    latestVersion: '2.3.095',
    reportReceivedAt: '2026-12-29T10:00:00Z',
    check: {
      status: 'idle',
      checkedAt: '2026-12-29T10:05:00Z',
      updateAvailable: true,
      downgrade: false,
      source: 'https://example.test/firmware.ota',
      releaseNotes: 'Fixes\nThings',
    },
    ...overrides,
  };
}

test('parses a complete firmware summary and keeps check metadata', () => {
  expect(parseFirmwareSummary(fixture())).toEqual(fixture());
});

test('accepts absent optional fields and transient/failed checks', () => {
  expect(parseFirmwareSummary({ version: 1, otaSupported: false, state: 'unknown' })).toEqual({
    version: 1,
    otaSupported: false,
    state: 'unknown',
  });
  expect(
    parseFirmwareSummary({
      ...fixture(),
      check: { status: 'checking', updateAvailable: true, checkedAt: '2026-12-29T10:05:00Z' },
    })?.check
  ).toEqual({ status: 'checking', checkedAt: '2026-12-29T10:05:00Z' });
  expect(
    parseFirmwareSummary({
      ...fixture(),
      check: { status: 'failed', error: 'timeout', updateAvailable: true, source: 'https://x.test' },
    })?.check
  ).toEqual({ status: 'failed', error: 'timeout' });
  expect(
    parseFirmwareSummary({
      ...fixture(),
      check: { status: 'partial', updateAvailable: true },
    })
  ).toEqual({
    version: 1,
    otaSupported: true,
    manufacturer: 'IKEA',
    model: 'TRADFRI bulb',
    state: 'available',
    installedVersion: '2.3.093',
    latestVersion: '2.3.095',
    reportReceivedAt: '2026-12-29T10:00:00Z',
  });
});

test('rejects summaries with invalid required shape rather than trusting them', () => {
  for (const value of [
    null,
    undefined,
    'firmware',
    [],
    {},
    { ...fixture(), version: 2 },
    { ...fixture(), version: '1' },
    { ...fixture(), otaSupported: 'yes' },
  ]) {
    expect(parseFirmwareSummary(value)).toBeUndefined();
  }
});

test('normalizes unknown state and drops invalid optional fields', () => {
  expect(parseFirmwareSummary({ ...fixture(), state: 'future-state' })?.state).toBe('unknown');
  const parsed = parseFirmwareSummary({
    ...fixture(),
    manufacturer: 'x\u0007y',
    model: 'm'.repeat(121),
    installedVersion: 'v'.repeat(65),
    latestVersion: 'valid',
    reportReceivedAt: 'not-a-date',
    progress: 25,
  });
  expect(parsed).toEqual({
    version: 1,
    otaSupported: true,
    state: 'available',
    latestVersion: 'valid',
    check: {
      status: 'idle',
      checkedAt: '2026-12-29T10:05:00Z',
      updateAvailable: true,
      downgrade: false,
      source: 'https://example.test/firmware.ota',
      releaseNotes: 'Fixes\nThings',
    },
  });
});

test('keeps progress and remaining only while updating and within bounds', () => {
  const updating = parseFirmwareSummary({
    ...fixture(),
    state: 'updating',
    progress: 13.37,
    remainingSeconds: 219,
  });
  expect(updating?.progress).toBe(13.37);
  expect(updating?.remainingSeconds).toBe(219);
  for (const progress of [-1, 101, '50', Number.NaN, null]) {
    expect(parseFirmwareSummary({ ...fixture(), state: 'updating', progress })?.progress).toBeUndefined();
  }
  expect(parseFirmwareSummary({ ...fixture(), state: 'updating', remainingSeconds: 604801 })?.remainingSeconds).toBeUndefined();
  expect(parseFirmwareSummary({ ...fixture(), progress: 50 })?.progress).toBeUndefined();
});

test('bounds strings and rejects control characters while preserving notes newlines', () => {
  const notes = parseFirmwareSummary({
    ...fixture(),
    check: {
      status: 'idle',
      updateAvailable: false,
      releaseNotes: 'line one\nline two',
      source: 'bad\nsource',
    },
  });
  expect(notes?.check).toEqual({ status: 'idle', updateAvailable: false, releaseNotes: 'line one\nline two' });
  const bounded = parseFirmwareSummary({
    ...fixture(),
    check: {
      status: 'idle',
      updateAvailable: true,
      source: 's'.repeat(2049),
      releaseNotes: 'n'.repeat(4001),
    },
  });
  expect(bounded?.check).toEqual({ status: 'idle', updateAvailable: true });
});

test('parses valid transient update-request overlays and drops invalid ones', () => {
  expect(
    parseFirmwareSummary({ ...fixture(), updateRequest: { state: 'requesting', action: 'update' } })?.updateRequest
  ).toEqual({ state: 'requesting', action: 'update' });
  expect(
    parseFirmwareSummary({
      ...fixture(),
      updateRequest: { state: 'failed', action: 'abort', error: 'timeout' },
    })?.updateRequest
  ).toEqual({ state: 'failed', action: 'abort', error: 'timeout' });
  expect(
    parseFirmwareSummary({ ...fixture(), updateRequest: { state: 'weird', action: 'update' } })?.updateRequest
  ).toBeUndefined();
  expect(
    parseFirmwareSummary({ ...fixture(), updateRequest: { state: 'failed', action: 'bogus', error: 'nope' } })?.updateRequest
  ).toEqual({ state: 'failed' });
});
