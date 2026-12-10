import { describe, expect, test } from '@jest/globals';
import {
  DEFAULT_PANEL_KIOSK,
  hashExitPin,
  isValidExitPin,
  parsePanelKioskSettings,
  verifyExitPin,
} from '@/domain/panel-kiosk';

describe('panel kiosk settings', () => {
  test('parses valid settings and falls back on malformed values', async () => {
    expect(parsePanelKioskSettings(null)).toEqual(DEFAULT_PANEL_KIOSK);
    expect(parsePanelKioskSettings({ wakeLock: false, exitPinHash: 'fnv:deadbeef' })).toEqual({
      wakeLock: false,
      exitPinHash: 'fnv:deadbeef',
    });
    expect(parsePanelKioskSettings({ wakeLock: 'yes', exitPinHash: 'plain:1234' })).toEqual(DEFAULT_PANEL_KIOSK);
    expect(parsePanelKioskSettings({ wakeLock: true, exitPinHash: 'sha256:abc123' }).exitPinHash).toBeNull();
    expect(parsePanelKioskSettings({ wakeLock: true, exitPinHash: 'sha256:' + 'a'.repeat(63) }).exitPinHash).toBeNull();
    expect(parsePanelKioskSettings({ wakeLock: true, exitPinHash: 'sha256:' + 'a'.repeat(64) }).exitPinHash).toBe(
      'sha256:' + 'a'.repeat(64)
    );

    const hash = await hashExitPin('4821');
    expect(hash).not.toBeNull();
    expect(parsePanelKioskSettings({ wakeLock: true, exitPinHash: hash }).exitPinHash).toBe(hash);
  });

  test('accepts only 4-8 digit PINs', () => {
    expect(isValidExitPin('1234')).toBe(true);
    expect(isValidExitPin('12345678')).toBe(true);
    expect(isValidExitPin('123')).toBe(false);
    expect(isValidExitPin('123456789')).toBe(false);
    expect(isValidExitPin('12a4')).toBe(false);
  });

  test('hashes and verifies a PIN without storing it verbatim', async () => {
    const hash = await hashExitPin('4821');
    expect(hash).not.toBeNull();
    expect(hash).not.toContain('4821');
    expect(hash?.startsWith('sha256:') || hash?.startsWith('fnv:')).toBe(true);
    // The FNV fallback is always stored so a browser that loses SubtleCrypto can verify.
    expect(hash).toContain('fnv:');
    await expect(verifyExitPin('4821', hash)).resolves.toBe(true);
    await expect(verifyExitPin('4822', hash)).resolves.toBe(false);
    await expect(hashExitPin('12')).resolves.toBeNull();
  });

  test('an unset PIN never blocks exit', async () => {
    await expect(verifyExitPin('0000', null)).resolves.toBe(true);
  });
});
