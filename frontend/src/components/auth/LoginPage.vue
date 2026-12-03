<script setup lang="ts">
  import { ref } from 'vue';
  import { useLoginSession } from '@/composables/useLoginSession';
  import AppLogo from '@/components/ui/AppLogo.vue';
  import UiIcon from '@/components/ui/UiIcon.vue';
  import GoogleIcon from '@/components/icons/GoogleIcon.vue';

  const { mode, pinRequired, pinError, localSignInUrl, modeError, busy, statusText, unavailable, check, signIn, signingIn, error } =
    useLoginSession();
  // Set while the browser submits the PIN form; the page then navigates away.
  const pinSubmitting = ref(false);
  const year = new Date().getFullYear();
</script>

<template>
  <div class="nh-login">
    <main class="nh-login-card" aria-labelledby="login-title">
      <AppLogo :size="72" class="nh-login-logo" />
      <div>
        <h1 id="login-title">Welcome home</h1>
        <p class="nh-muted">{{ mode === 'local' ? 'Connect to your hub on the local network.' : 'Connect to see and control your devices.' }}</p>
      </div>

      <p v-if="busy" role="status">{{ statusText }}</p>
      <template v-else-if="unavailable">
        <p class="nh-alert is-danger" role="alert">
          <UiIcon name="offline" /><span>{{ modeError || 'Could not reach the hub to check your session.' }} Check your connection and retry.</span>
        </p>
        <button type="button" class="nh-google" @click="check">Retry connection</button>
      </template>
      <template v-else>
        <!-- A top-level form POST, so the hub sets the session cookie and redirects as in the PIN-less flow. -->
        <form v-if="mode === 'local' && pinRequired" class="nh-login-pin" method="post" :action="localSignInUrl" @submit="pinSubmitting = true">
          <label for="login-pin">Hub PIN</label>
          <input
            id="login-pin"
            class="nh-input"
            name="pin"
            type="password"
            inputmode="numeric"
            autocomplete="off"
            required
            :aria-invalid="pinError ? 'true' : undefined"
            :aria-describedby="pinError ? 'login-pin-error' : undefined"
          />
          <button type="submit" class="nh-google" :disabled="pinSubmitting" :aria-busy="pinSubmitting || undefined">
            <span v-if="pinSubmitting" class="nh-spin" aria-hidden="true" />
            <UiIcon v-else name="home" />
            <span>{{ pinSubmitting ? 'Connecting…' : 'Continue on local network' }}</span>
          </button>
          <p v-if="pinError" id="login-pin-error" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ pinError }}</span></p>
        </form>
        <button v-else type="button" class="nh-google" :disabled="signingIn" :aria-busy="signingIn || undefined" @click="signIn">
          <span v-if="signingIn" class="nh-spin" aria-hidden="true" />
          <UiIcon v-else-if="mode === 'local'" name="home" />
          <GoogleIcon v-else class="nh-google-ic" aria-hidden="true" />
          <span>{{ signingIn ? 'Connecting…' : mode === 'local' ? 'Continue on local network' : 'Sign in with Google' }}</span>
        </button>
        <p v-if="error" class="nh-alert is-danger" role="alert"><UiIcon name="error" /><span>{{ error }}</span></p>
        <p v-if="mode === 'local'" class="nh-login-note">
          <UiIcon name="home" />Local access uses the shared Offline User session{{ pinRequired ? ' and the hub PIN' : '' }}. No Google account is needed.
        </p>
        <p v-else class="nh-login-note"><UiIcon name="secure" />You will be sent to Google to sign in, then brought back here.</p>
      </template>
    </main>
    <footer class="nh-login-foot">© {{ year }} NodeHerder</footer>
  </div>
</template>

<style scoped>
  .nh-login {
    min-height: 100dvh;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 1.5rem;
    padding: 1.5rem 1rem;
    background:
      radial-gradient(50rem 30rem at 0% 0%, var(--nh-accent-soft), transparent 70%),
      radial-gradient(40rem 30rem at 100% 100%, color-mix(in srgb, var(--dk-lamp) 14%, transparent), transparent 70%),
      var(--nh-bg);
  }
  .nh-login-card {
    width: min(25rem, 100%);
    display: flex;
    flex-direction: column;
    gap: 1.25rem;
    padding: 2rem;
    background: var(--nh-surface);
    border: var(--nh-border-w) solid var(--nh-border);
    border-radius: var(--nh-radius-l);
    box-shadow: var(--nh-shadow-2);
  }
  .nh-login-logo :deep(.nh-logo-word) {
    font-size: 1.5rem;
  }
  h1 {
    font-size: 1.45rem;
    margin-bottom: 0.25rem;
  }
  p {
    margin: 0;
  }
  .nh-google {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    gap: 0.75rem;
    width: 100%;
    min-height: 3rem;
    border-radius: 99px;
    border: var(--nh-border-w) solid var(--nh-border-strong);
    background: var(--nh-surface);
    color: var(--nh-text);
    font-weight: 600;
    cursor: pointer;
    transition:
      background var(--nh-motion),
      box-shadow var(--nh-motion);
  }
  .nh-login-pin {
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  .nh-login-pin label {
    font-weight: 600;
  }
  .nh-google:hover:not(:disabled) {
    background: var(--nh-surface-2);
    box-shadow: var(--nh-shadow-1);
  }
  .nh-google:disabled {
    opacity: 0.6;
    cursor: progress;
  }
  .nh-google-ic {
    width: 1.25rem;
    height: 1.25rem;
  }
  .nh-login-note {
    display: flex;
    align-items: flex-start;
    gap: 0.5rem;
    font-size: 0.8rem;
    color: var(--nh-text-muted);
  }
  .nh-login-note .nh-ic {
    color: var(--nh-ok);
  }
  .nh-login-foot {
    font-size: 0.8rem;
    color: var(--nh-text-muted);
  }
  @media (max-width: 420px) {
    .nh-login-card {
      padding: 1.5rem 1.25rem;
    }
  }
</style>
