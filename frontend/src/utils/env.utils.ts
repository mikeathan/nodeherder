import { getEnv } from '@/config/env';

type WebSocketLocation = Pick<Location, 'protocol' | 'host'>;

/**
 * Returns the configured WebSocket URL, or derives one from the page when the build
 * leaves it empty. Deriving at runtime keeps the production bundle independent of the
 * deployment scheme and hostname (spec 108).
 */
export function resolveWebSocketUrl(raw: string, location?: WebSocketLocation): string {
  const configured = raw.trim();
  if (configured) return configured;
  if (!location) throw new Error('VITE_WS_BASE_URL is empty and no browser location is available');

  const scheme = location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${scheme}//${location.host}/ws`;
}

export function getAllowedOrigins(): string[] {
  const envOrigins = getEnv('VITE_API_BASE_URL');

  let allowed: string[] = [];
  if (envOrigins) {
    allowed = envOrigins
      .split(',')
      .map((s: string) => s.trim())
      .filter(Boolean)
      .map((s: string) => {
        try {
          return new URL(s, window.location.href).origin;
        } catch {
          return null;
        }
      })
      .filter((o): o is string => !!o);
  }

  // Include current page origin as safe default
  if (typeof window !== 'undefined' && !allowed.includes(window.location.origin)) {
    allowed.push(window.location.origin);
  }

  return Array.from(new Set(allowed));
}
