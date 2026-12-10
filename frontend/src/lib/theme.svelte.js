// App theme: resolves the saved setting to 'dark' | 'light', writes it to
// <html data-theme> (always, so the DOM state is explicit) and mirrors the
// resolved value to localStorage for the pre-paint script in index.html.
import { prefs, settings } from './settings/store.svelte.js';

export const THEME_STORAGE_KEY = 'br.theme.resolved';

// Pure. Unknown values (including a not-yet-supported 'system') resolve to dark,
// the app's home theme. Later steps extend this with a systemDark argument.
export function resolveTheme(theme) {
  return theme === 'light' ? 'light' : 'dark';
}

export function applyTheme(resolved) {
  document.documentElement.dataset.theme = resolved;
  try {
    localStorage.setItem(THEME_STORAGE_KEY, resolved);
  } catch {
    // Storage unavailable: only the pre-paint hint is lost.
  }
}

// The setting the page should currently show. A live-preview override
// (unsaved Settings draft) slots in here ahead of the saved value.
const wantedTheme = () => prefs().theme;

// Applies the theme now and again whenever the saved settings change, so Save
// switches it live. Until settings have loaded it leaves the pre-paint theme
// (and its localStorage mirror) alone, so a light user sees no dark flash.
// Returns a stop function.
export function startTheme() {
  return $effect.root(() => {
    $effect(() => {
      if (!settings.loaded) return;
      applyTheme(resolveTheme(wantedTheme()));
    });
  });
}
