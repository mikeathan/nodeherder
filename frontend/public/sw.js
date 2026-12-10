/*
 * Panel/app shell cache (FEAT-11). Caches only same-origin static assets and navigation
 * HTML; API, WebSocket and test-only routes always go to the network. This keeps an
 * installed panel usable across a brief network drop without caching household data.
 */
// Registration appends the app version so each release activates a fresh cache and the
// previous one is deleted, instead of retaining every hashed asset forever.
const CACHE_VERSION = new URL(self.location.href).searchParams.get('v') || 'dev';
const CACHE = `nodeherder-shell-${CACHE_VERSION}`;
const SHELL = [
  '/',
  '/index.html',
  '/manifest.webmanifest',
  '/nodeherder.svg',
  '/icons/icon-192.png',
  '/icons/icon-512.png',
  '/icons/icon-maskable-512.png',
  '/icons/apple-touch-icon-180.png',
];

// Updates wait for the next full reload/close. Skipping waiting here would let a new
// worker delete the old cache while an open panel is still loading old chunks.
self.addEventListener('install', (event) => {
  event.waitUntil(
    caches
      .open(CACHE)
      .then((cache) => Promise.allSettled(SHELL.map((url) => cache.add(url))))
  );
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((keys) => Promise.all(keys.filter((key) => key.startsWith('nodeherder-shell-') && key !== CACHE).map((key) => caches.delete(key))))
      .then(() => self.clients.claim())
  );
});

function isCacheable(request) {
  const url = new URL(request.url);
  return (
    url.origin === self.location.origin &&
    url.pathname !== '/api' &&
    !url.pathname.startsWith('/api/') &&
    url.pathname !== '/ws' &&
    !url.pathname.startsWith('/__')
  );
}

function put(request, response) {
  if (!response || !response.ok || response.type !== 'basic') return;
  if (request.headers.has('range')) return;
  void caches.open(CACHE).then((cache) => cache.put(request, response.clone())).catch(() => undefined);
}

self.addEventListener('fetch', (event) => {
  const request = event.request;
  if (request.method !== 'GET' || !isCacheable(request)) return;
  const url = new URL(request.url);
  if (url.protocol !== 'http:' && url.protocol !== 'https:') return;

  if (request.mode === 'navigate') {
    event.respondWith(
      fetch(request)
        .then((response) => {
          put(request, response);
          return response;
        })
        .catch(async () => (await caches.match(request)) ?? (await caches.match('/index.html')) ?? Response.error())
    );
    return;
  }

  event.respondWith(
    caches.match(request).then((cached) => {
      if (cached) return cached;
      return fetch(request).then((response) => {
        put(request, response);
        return response;
      });
    })
  );
});
