/*
 * One browser-local kiosk preference for panel mode (FEAT-11): wake-lock on/off and
 * an optional exit PIN digest. Shared so the panel and its settings dialog observe the
 * same values. Never stores household data (FE-05).
 */
import { ref } from 'vue';
import {
  DEFAULT_PANEL_KIOSK,
  PANEL_KIOSK_STORAGE_KEY,
  hashExitPin,
  parsePanelKioskSettings,
  verifyExitPin as verifyExitPinDigest,
  type PanelKioskSettings,
} from '@/domain/panel-kiosk';
import { safeStorage } from '@/utils/storage';

function read(): PanelKioskSettings {
  const raw = safeStorage.getItem(PANEL_KIOSK_STORAGE_KEY);
  if (!raw) return { ...DEFAULT_PANEL_KIOSK };
  try {
    return parsePanelKioskSettings(JSON.parse(raw));
  } catch {
    return { ...DEFAULT_PANEL_KIOSK };
  }
}

const settings = ref<PanelKioskSettings>(read());

function persist() {
  safeStorage.setItem(PANEL_KIOSK_STORAGE_KEY, JSON.stringify(settings.value));
}

/**
 * Shared panel kiosk preferences. `settings` is reactive; mutations go through
 * `setWakeLock`/`saveExitPin` so storage stays in sync. PIN values are hashed by
 * `saveExitPin` and never persisted or transmitted verbatim.
 */
export function usePanelKiosk() {
  /** Enables or disables the screen wake lock preference. */
  function setWakeLock(enabled: boolean) {
    settings.value = { ...settings.value, wakeLock: enabled };
    persist();
  }

  /**
   * Sets a new PIN, or clears it with `null`. Returns false for an invalid PIN or a
   * hashing failure; the caller should surface that outcome to the user.
   */
  async function saveExitPin(pin: string | null): Promise<boolean> {
    if (pin === null) {
      settings.value = { ...settings.value, exitPinHash: null };
      persist();
      return true;
    }
    const exitPinHash = await hashExitPin(pin);
    if (!exitPinHash) return false;
    settings.value = { ...settings.value, exitPinHash };
    persist();
    return true;
  }

  /** Resolves true when `pin` matches the stored digest; an unset PIN always matches. */
  function verifyExitPin(pin: string): Promise<boolean> {
    return verifyExitPinDigest(pin, settings.value.exitPinHash);
  }

  return { settings, setWakeLock, saveExitPin, verifyExitPin };
}
