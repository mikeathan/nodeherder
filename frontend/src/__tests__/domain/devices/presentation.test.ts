import { describe, expect, test } from '@jest/globals';
import {
  BATTERY_STARTING_GRACE_MS,
  MAINS_STARTING_GRACE_MS,
  PRESENTATION_LABEL,
  PRESENTATION_SHORT_DETAIL,
  PRESENTATION_TONE,
  isLastKnownStatus,
  presentationStatus,
} from '@/domain/devices/presentation';
import { device } from '../../helpers/devices';

const NOW = Date.parse('2026-12-10T12:00:00Z');
const iso = (offsetMs: number) => new Date(NOW - offsetMs).toISOString();

describe('device presentation status', () => {
  test('keeps confirmed availability and disabled precedence', () => {
    expect(presentationStatus(device('on'), false, NOW)).toBe('online');
    expect(presentationStatus(device('off', { availability: 'offline' as never }), false, NOW)).toBe('offline');
    expect(presentationStatus(device('dis', { availability: 'offline' as never }), true, NOW)).toBe('disabled');
  });

  test('uses the mains restore grace for unknown devices', () => {
    expect(presentationStatus(device('recent', { availability: 'unknown' as never, last_seen: iso(MAINS_STARTING_GRACE_MS - 1) }), false, NOW)).toBe('starting');
    expect(presentationStatus(device('old', { availability: 'unknown' as never, last_seen: iso(MAINS_STARTING_GRACE_MS + 1) }), false, NOW)).toBe('not-reporting');
  });

  test('uses the longer battery grace', () => {
    const battery = { power_source: 'battery' };
    expect(presentationStatus(device('recent', { ...battery, availability: 'unknown' as never, last_seen: iso(BATTERY_STARTING_GRACE_MS - 1) }), false, NOW)).toBe('starting');
    expect(presentationStatus(device('old', { ...battery, availability: 'unknown' as never, last_seen: iso(BATTERY_STARTING_GRACE_MS + 1) }), false, NOW)).toBe('not-reporting');
  });

  test('missing or malformed timestamps are unknown, not not-reporting', () => {
    expect(presentationStatus(device('missing', { availability: 'unknown' as never, last_seen: '' }), false, NOW)).toBe('unknown');
    expect(presentationStatus(device('bad', { availability: 'unknown' as never, last_seen: 'not-a-date' }), false, NOW)).toBe('unknown');
    expect(presentationStatus(device('future', { availability: 'unknown' as never, last_seen: iso(-60_000) }), false, NOW)).toBe('starting');
  });

  test('labels, tones and last-known semantics are explicit', () => {
    expect(PRESENTATION_LABEL['not-reporting']).toBe('Not reporting');
    expect(PRESENTATION_TONE['not-reporting']).toBe('warn');
    expect(PRESENTATION_TONE.starting).toBe('muted');
    expect(isLastKnownStatus('not-reporting')).toBe(true);
    expect(isLastKnownStatus('starting')).toBe(true);
    expect(isLastKnownStatus('offline')).toBe(true);
    expect(isLastKnownStatus('online')).toBe(false);
    expect(isLastKnownStatus('unknown')).toBe(false);
  });

  test('short tile details stay compact for states without a relative age', () => {
    expect(PRESENTATION_SHORT_DETAIL.starting).toBe('waiting');
    expect(PRESENTATION_SHORT_DETAIL.unknown).toBe('no updates');
    expect(PRESENTATION_SHORT_DETAIL['not-reporting']).toBe('');
    expect(PRESENTATION_SHORT_DETAIL.offline).toBe('');
    expect(PRESENTATION_SHORT_DETAIL.disabled).toBe('');
    expect(PRESENTATION_SHORT_DETAIL.online).toBe('');
  });
});
