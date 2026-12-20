/*
 * Shared open state for the global search palette. The header/drawer triggers and the
 * single dialog instance in the app shell coordinate through this module-level ref.
 */
import { ref } from 'vue';

const open = ref(false);

/** ARIA keybinding token list for the non-panel search shortcut. */
export const GLOBAL_SEARCH_ARIA_KEYSHORTCUTS = 'Control+K Meta+K';

/** Opens the shared palette; the mounted non-panel dialog owns its lifecycle and focus. */
function show() {
  open.value = true;
}

/** Closes the shared palette; the dialog clears its query and stops active source reads. */
function hide() {
  open.value = false;
}

/**
 * Shared palette visibility controls.
 *
 * @returns Reactive `open` flag plus `show`/`hide` mutators; state lives for the browser session only.
 */
export function useGlobalSearchPanel() {
  return {
    open,
    show,
    hide,
  };
}
