/*
 * Shared editor state for integration signals (spec 131). One lazy read per editor mount;
 * children receive the typed context through provide/inject instead of prop drilling.
 */
import { inject, onScopeDispose, provide, ref, type InjectionKey, type Ref } from 'vue';
import { getAutomationSignals } from '@/services/automation-signals.service';
import type { AutomationSignalCatalog } from '@/types/automation-signals.type';

/** Reactive integration catalog and its explicit loading/error/retry state. */
export type IntegrationSignalsContext = {
  catalog: Ref<AutomationSignalCatalog | null>;
  loading: Ref<boolean>;
  loaded: Ref<boolean>;
  error: Ref<string>;
  reload: () => Promise<boolean>;
};

const integrationSignalsKey: InjectionKey<IntegrationSignalsContext> = Symbol('integration-signals');

function emptyContext(): IntegrationSignalsContext {
  return {
    catalog: ref(null),
    loading: ref(false),
    loaded: ref(false),
    error: ref(''),
    reload: async () => false,
  };
}

function createContext(): IntegrationSignalsContext {
  const catalog = ref<AutomationSignalCatalog | null>(null);
  const loading = ref(false);
  const loaded = ref(false);
  const error = ref('');
  let controller: AbortController | null = null;

  /** Loads/retries the catalog, aborting on editor unmount and ignoring stale responses. */
  async function load(): Promise<boolean> {
    if (loading.value) return false;
    controller?.abort();
    const active = new AbortController();
    controller = active;
    loading.value = true;
    error.value = '';
    try {
      const result = await getAutomationSignals(active.signal);
      if (controller !== active) return false;
      catalog.value = result;
      loaded.value = true;
      return true;
    } catch (caught) {
      if (active.signal.aborted || controller !== active) return false;
      error.value = caught instanceof Error ? caught.message : 'Integration values could not be loaded.';
      return false;
    } finally {
      if (controller === active) {
        controller = null;
        loading.value = false;
      }
    }
  }

  onScopeDispose(() => {
    controller?.abort();
    controller = null;
    loading.value = false;
  });

  return { catalog, loading, loaded, error, reload: load };
}

/**
 * Creates and starts a standalone integration catalog loader for screens such as the
 * automations list. Aborts on the owning scope's disposal; callers read refs directly.
 */
export function useIntegrationSignalsCatalog(): IntegrationSignalsContext {
  const context = createContext();
  void context.reload();
  return context;
}

/**
 * Creates and provides the editor's shared integration signal catalog, starting its load.
 * Must be called from the editor setup scope; descendants consume it with the context helper.
 */
export function provideIntegrationSignals(): IntegrationSignalsContext {
  const context = createContext();
  provide(integrationSignalsKey, context);
  void context.reload();
  return context;
}

/** Reads the provided integration catalog context; returns inert state outside the editor. */
export function useIntegrationSignalsContext(): IntegrationSignalsContext {
  return inject(integrationSignalsKey, emptyContext());
}
