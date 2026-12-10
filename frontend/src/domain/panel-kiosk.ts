/*
 * Panel kiosk preferences (FEAT-11 / FEUI-06). These are browser-local presentation
 * preferences, not authentication: the exit PIN deters a passer-by from leaving the
 * wall panel, and is never sent to the hub. The PIN is stored as a salted digest so
 * the preference file does not contain it verbatim.
 */
/** Browser-local panel kiosk preferences. `exitPinHash` is null when no PIN is set. */
export type PanelKioskSettings = {
  wakeLock: boolean;
  exitPinHash: string | null;
};

/** Browser storage key for the kiosk preference object. */
export const PANEL_KIOSK_STORAGE_KEY = 'nodeherder_panel_kiosk';
/** Minimum accepted exit-PIN length. */
export const EXIT_PIN_MIN_LENGTH = 4;
/** Maximum accepted exit-PIN length. */
export const EXIT_PIN_MAX_LENGTH = 8;

/** Default kiosk preference: keep the panel awake and leave the exit lock off. */
export const DEFAULT_PANEL_KIOSK: PanelKioskSettings = {
  wakeLock: true,
  exitPinHash: null,
};

type HashAlgorithm = 'sha256' | 'fnv';
type HashPart = { algorithm: HashAlgorithm; salt: string; digest: string };

/** Returns true when `pin` is 4–8 decimal digits; no other characters are accepted. */
export function isValidExitPin(pin: string): boolean {
  return new RegExp(`^\\d{${EXIT_PIN_MIN_LENGTH},${EXIT_PIN_MAX_LENGTH}}$`).test(pin);
}

/**
 * Parses a stored preference object, falling back to defaults for malformed values.
 * A malformed/truncated digest is discarded rather than becoming a permanent lockout.
 */
export function parsePanelKioskSettings(raw: unknown): PanelKioskSettings {
  if (typeof raw !== 'object' || raw === null) return { ...DEFAULT_PANEL_KIOSK };
  const wakeLock = Reflect.get(raw, 'wakeLock');
  const exitPinHash = Reflect.get(raw, 'exitPinHash');
  return {
    wakeLock: typeof wakeLock === 'boolean' ? wakeLock : DEFAULT_PANEL_KIOSK.wakeLock,
    exitPinHash: typeof exitPinHash === 'string' && parseHashParts(exitPinHash) ? exitPinHash : null,
  };
}

function toHex(bytes: Uint8Array): string {
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
}

function randomSalt(): string {
  const cryptoApi = globalThis.crypto;
  if (cryptoApi?.getRandomValues) {
    const bytes = new Uint8Array(16);
    cryptoApi.getRandomValues(bytes);
    return toHex(bytes);
  }
  return Math.random().toString(16).slice(2).padEnd(32, '0').slice(0, 32);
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

/**
 * Parses the stored digest format. Current hashes are salted and may carry a SHA-256
 * part plus an FNV fallback: `sha256:<salt>:<digest>|fnv:<salt>:<digest>`. Legacy
 * unsalted values (`sha256:<digest>` / `fnv:<digest>`) remain verifiable.
 */
function parseHashParts(hash: string): HashPart[] | null {
  const parts: HashPart[] = [];
  for (const part of hash.split('|')) {
    const salted = /^(sha256|fnv):([0-9a-f]{32}):([0-9a-f]+)$/.exec(part);
    if (salted) {
      const algorithm = salted[1] as HashAlgorithm;
      const expected = algorithm === 'sha256' ? 64 : 8;
      if (salted[3].length !== expected) return null;
      parts.push({ algorithm, salt: salted[2], digest: salted[3] });
      continue;
    }
    const legacy = /^(sha256|fnv):([0-9a-f]+)$/.exec(part);
    if (legacy) {
      const algorithm = legacy[1] as HashAlgorithm;
      const expected = algorithm === 'sha256' ? 64 : 8;
      if (legacy[2].length !== expected) return null;
      parts.push({ algorithm, salt: '', digest: legacy[2] });
      continue;
    }
    return null;
  }
  if (!parts.length || new Set(parts.map((part) => part.algorithm)).size !== parts.length) return null;
  return parts;
}

async function digestPin(pin: string, algorithm: HashAlgorithm, salt: string): Promise<string | null> {
  const input = salt ? `${salt}:${pin}` : `nodeherder-panel:${pin}`;
  if (algorithm === 'sha256') {
    const subtle = globalThis.crypto?.subtle;
    if (!subtle || typeof TextEncoder === 'undefined') return null;
    try {
      const buffer = await subtle.digest('SHA-256', new TextEncoder().encode(input));
      return toHex(new Uint8Array(buffer));
    } catch {
      return null;
    }
  }
  return fnv1a(input);
}

function equalConstantTime(left: string, right: string): boolean {
  if (left.length !== right.length) return false;
  let difference = 0;
  for (let index = 0; index < left.length; index += 1) {
    difference |= left.charCodeAt(index) ^ right.charCodeAt(index);
  }
  return difference === 0;
}

/**
 * Hashes a valid PIN with a random salt. SHA-256 is included when available and an
 * FNV fallback is always included so a browser that loses SubtleCrypto can still verify
 * the local deterrent. Returns null for an invalid PIN.
 */
export async function hashExitPin(pin: string): Promise<string | null> {
  if (!isValidExitPin(pin)) return null;
  const salt = randomSalt();
  const sha = await digestPin(pin, 'sha256', salt);
  const fnv = await digestPin(pin, 'fnv', salt);
  return sha ? `sha256:${salt}:${sha}|fnv:${salt}:${fnv}` : `fnv:${salt}:${fnv}`;
}

/**
 * Verifies a PIN against a stored digest. An unset hash accepts any PIN. SHA-256 is
 * preferred; if it is unavailable or errors, the FNV fallback keeps the panel usable.
 */
export async function verifyExitPin(pin: string, hash: string | null): Promise<boolean> {
  if (!hash) return true;
  if (!isValidExitPin(pin)) return false;
  const parts = parseHashParts(hash);
  if (!parts) return false;

  const sha = parts.find((part) => part.algorithm === 'sha256');
  if (sha && globalThis.crypto?.subtle) {
    const candidate = await digestPin(pin, 'sha256', sha.salt);
    if (candidate) return equalConstantTime(candidate, sha.digest);
  }
  const fnv = parts.find((part) => part.algorithm === 'fnv');
  if (!fnv) return false;
  const candidate = await digestPin(pin, 'fnv', fnv.salt);
  return candidate !== null && equalConstantTime(candidate, fnv.digest);
}
