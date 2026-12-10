/*
 * Registers the offline app-shell worker (FEAT-11). Disabled in development and in the
 * browser-test bundle so cached assets cannot race test navigation; the offline test
 * opts in explicitly with `?sw=1` on an e2e build.
 */
export function registerServiceWorker() {
  if (typeof window === 'undefined' || !('serviceWorker' in navigator)) return;
  if (!import.meta.env.PROD) return;
  const e2e = import.meta.env.MODE === 'e2e';
  if (e2e && !new URLSearchParams(window.location.search).has('sw')) return;

  const register = () => {
    const version = typeof __APP_VERSION__ === 'string' ? __APP_VERSION__ : 'dev';
    void navigator.serviceWorker.register(`/sw.js?v=${encodeURIComponent(version)}`).catch(() => undefined);
  };
  if (document.readyState === 'complete') register();
  else window.addEventListener('load', register, { once: true });
}
