import { computed, onBeforeUnmount, onMounted, readonly, ref } from 'vue';
import { useRoute } from 'vue-router';
import { useSession } from '@/composables/useSession';
import { getAuthMode, localSignInUrl } from '@/services/auth.service';
import type { AuthMode } from '@/services/auth.service';
import { AUTH_RETURN_PARAM } from '@/composables/useSession';

/** Messages for the ?auth= values the hub returns after refusing a local sign-in PIN. */
const PIN_RESULTS: Record<string, string> = {
  'pin-invalid': 'That PIN is not right. Try again.',
  'pin-locked': 'Too many wrong PINs. Wait a minute, then try again.',
};

/** Reads and clears a refused-PIN result from the URL. */
function takePinResult(): string {
  const params = new URLSearchParams(window.location.search);
  const message = PIN_RESULTS[params.get(AUTH_RETURN_PARAM) ?? ''];
  if (!message) return '';
  window.history.replaceState({}, document.title, window.location.pathname);
  return message;
}

/** Owns sign-in checks and recovery for the lifetime of the standalone login page. */
export function useLoginSession() {
  const route = useRoute();
  const session = useSession();
  const mode = ref<AuthMode | null>(null);
  const pinRequired = ref(false);
  const pinError = ref('');
  const checking = ref(true);
  const modeError = ref('');
  const unavailable = computed(() => session.validation.value === 'unavailable' || modeError.value !== '');
  const busy = computed(() => checking.value || session.isAuthenticated.value);
  const statusText = computed(() => session.isAuthenticated.value ? 'Opening your home…' : 'Checking your session…');
  let active = true;
  let pending: Promise<void> | null = null;

  async function checkSession() {
    if (await session.completeOAuthReturn(route)) return;
    await session.resumeSession(route);
  }

  async function runCheck() {
    const [sessionResult, modeResult] = await Promise.allSettled([checkSession(), getAuthMode()]);
    if (!active) return;

    if (modeResult.status === 'fulfilled') {
      mode.value = modeResult.value.mode;
      pinRequired.value = modeResult.value.pinRequired;
    } else modeError.value = 'Could not check how to connect to the hub.';

    if (sessionResult.status === 'rejected') modeError.value = 'Could not check your session with the hub.';
  }

  function check(): Promise<void> {
    if (!active) return Promise.resolve();
    if (pending) return pending;

    checking.value = true;
    mode.value = null;
    pinRequired.value = false;
    modeError.value = '';
    session.error.value = '';
    pending = runCheck().finally(() => {
      pending = null;
      if (active) checking.value = false;
    });
    return pending;
  }

  function recover() {
    if (unavailable.value) void check();
  }

  function onVisibilityChange() {
    if (document.visibilityState === 'visible') recover();
  }

  onMounted(() => {
    pinError.value = takePinResult();
    void check();
    window.addEventListener('online', recover);
    window.addEventListener('focus', recover);
    document.addEventListener('visibilitychange', onVisibilityChange);
  });

  onBeforeUnmount(() => {
    active = false;
    window.removeEventListener('online', recover);
    window.removeEventListener('focus', recover);
    document.removeEventListener('visibilitychange', onVisibilityChange);
  });

  return {
    mode: readonly(mode),
    pinRequired: readonly(pinRequired),
    pinError: readonly(pinError),
    localSignInUrl: localSignInUrl(),
    modeError: readonly(modeError),
    busy,
    statusText,
    unavailable,
    check,
    signIn: session.signIn,
    signingIn: readonly(session.signingIn),
    error: readonly(session.error),
  };
}
