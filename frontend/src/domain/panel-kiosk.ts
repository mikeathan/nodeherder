/*
 * Panel kiosk preferences (FEAT-11 / FEUI-06). These are browser-local presentation
 * preferences, not authentication: the exit PIN deters a passer-by from leaving the
 * wall panel, and is never sent to the hub. The PIN is stored as a digest so the
 * preference file does not contain it verbatim.
 */
export type PanelKioskSettings = {
  wakeLock: boolean;
  exitPinHash: string | null;
};

export const PANEL_KIOSK_STORAGE_KEY = 'nodeherder_panel_kiosk';
export const EXIT_PIN_MIN_LENGTH = 4;
export const EXIT_PIN_MAX_LENGTH = 8;

export const DEFAULT_PANEL_KIOSK: PanelKioskSettings = {
  wakeLock: true,
  exitPinHash: null,
};

export function isValidExitPin(pin: string): boolean {
  return new RegExp(`^\\d{${EXIT_PIN_MIN_LENGTH},${EXIT_PIN_MAX_LENGTH}}$`).test(pin);
}

export function parsePanelKioskSettings(raw: unknown): PanelKioskSettings {
  if (typeof raw !== 'object' || raw === null) return { ...DEFAULT_PANEL_KIOSK };
  const wakeLock = Reflect.get(raw, 'wakeLock');
  const exitPinHash = Reflect.get(raw, 'exitPinHash');
  return {
    wakeLock: typeof wakeLock === 'boolean' ? wakeLock : DEFAULT_PANEL_KIOSK.wakeLock,
    exitPinHash: typeof exitPinHash === 'string' && /^(sha256|fnv):[0-9a-f]+$/.test(exitPinHash) ? exitPinHash : null,
  };
}

function toHex(bytes: Uint8Array): string {
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

/** Small non-crypto digest for contexts without SubtleCrypto (local deterrent only). */
function fnv1a(text: string): string {
  let hash = 0x811c9dc5;
  for (let index = 0; index < text.length; index += 1) {
    hash ^= text.charCodeAt(index);
    hash = Math.imul(hash, 0x01000193) >>> 0;
  }
  return hash.toString(16).padStart(8, '0');
}

async function digestPin(pin: string, algorithm: 'sha256' | 'fnv'): Promise<string | null> {
  const input = `nodeherder-panel:${pin}`;
  if (algorithm === 'sha256') {
    const subtle = globalThis.crypto?.subtle;
    if (!subtle || typeof TextEncoder === 'undefined') return null;
    const buffer = await subtle.digest('SHA-256', new TextEncoder().encode(input));
    return `sha256:${toHex(new Uint8Array(buffer))}`;
  }
  return `fnv:${fnv1a(input)}`;
}

export async function hashExitPin(pin: string): Promise<string | null> {
  if (!isValidExitPin(pin)) return null;
  return (await digestPin(pin, 'sha256')) ?? digestPin(pin, 'fnv');
}

export async function verifyExitPin(pin: string, hash: string | null): Promise<boolean> {
  if (!hash) return true;
  if (!isValidExitPin(pin)) return false;
  const algorithm = hash.startsWith('fnv:') ? 'fnv' : 'sha256';
  const candidate = await digestPin(pin, algorithm);
  if (!candidate || candidate.length !== hash.length) return false;
  let difference = 0;
  for (let index = 0; index < candidate.length; index += 1) {
    difference |= candidate.charCodeAt(index) ^ hash.charCodeAt(index);
  }
  return difference === 0;
}
