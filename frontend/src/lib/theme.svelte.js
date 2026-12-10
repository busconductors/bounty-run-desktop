// App theme: resolves the saved setting to 'dark' | 'light' (following the OS
// for 'system'), writes it to <html data-theme> (always, so the DOM state is
// explicit), mirrors the resolved value to localStorage for the pre-paint
// script in index.html, and tells the shell so the native window background
// matches.
import { prefs, settings } from './settings/store.svelte.js';
import { onSystemTheme, settingsApi } from './bridge/api.js';

export const THEME_STORAGE_KEY = 'br.theme.resolved';

// The OS preference. Dark until detection says otherwise: dark is the app's
// home theme, and what a failed detection resolves to.
export const system = $state({ dark: true });

// Pure. 'system' follows systemDark; dark and light pass through; anything
// else is dark.
export function resolveTheme(theme, systemDark = true) {
  if (theme === 'system') return systemDark ? 'dark' : 'light';
  return theme === 'light' ? 'light' : 'dark';
}

// An unsaved Settings choice shown live. It must never reach the pre-paint
// mirror, or a theme the user did not save would paint on the next launch.
const preview = $state({ theme: null });
export const setPreviewTheme = (theme) => {
  preview.theme = theme ?? null;
};
export const clearPreviewTheme = () => {
  preview.theme = null;
};

// mirror is the value stored for the next launch's pre-paint; it defaults to
// what is shown, and a preview passes the saved theme's value instead.
export function applyTheme(resolved, mirror = resolved) {
  document.documentElement.dataset.theme = resolved;
  try {
    localStorage.setItem(THEME_STORAGE_KEY, mirror);
  } catch {
    // Storage unavailable: only the pre-paint hint is lost.
  }
}

// The setting the page should currently show: the live preview (unsaved
// Settings draft) ahead of the saved value.
const wantedTheme = () => preview.theme ?? prefs().theme;

const defaultApi = {
  systemDark: settingsApi.systemDark,
  setWindowTheme: settingsApi.setWindowTheme,
  onSystemTheme,
};

// Fire and forget: a failing call only leaves the native background behind.
function paintWindow(api, resolved) {
  try {
    Promise.resolve(api.setWindowTheme(resolved)).catch(() => {});
  } catch {
    // Bridge unavailable.
  }
}

// Reads the OS preference from the Go bridge, falling back to matchMedia when
// the bridge is missing or errors, and to dark when both fail. Returns a stop
// function that removes every listener.
function trackSystemTheme(api, matchMedia) {
  let stopped = false;
  let unsubscribe = () => {};
  let removeMedia = () => {};
  let fresh = false; // an event arrived, so a slower initial read is stale

  const useMatchMedia = () => {
    try {
      const mq = matchMedia('(prefers-color-scheme: dark)');
      system.dark = mq.matches;
      const onChange = (e) => {
        system.dark = e.matches;
      };
      mq.addEventListener('change', onChange);
      removeMedia = () => mq.removeEventListener('change', onChange);
    } catch {
      system.dark = true;
    }
  };
  const fallback = () => {
    if (!stopped) useMatchMedia();
  };

  try {
    const sub = api.onSystemTheme((dark) => {
      fresh = true;
      system.dark = dark;
    });
    if (typeof sub === 'function') unsubscribe = sub;
  } catch {
    // No event channel: the initial read and matchMedia still work.
  }
  try {
    Promise.resolve(api.systemDark()).then((dark) => {
      if (!stopped && !fresh) system.dark = Boolean(dark);
    }, fallback);
  } catch {
    fallback();
  }

  return () => {
    stopped = true;
    unsubscribe();
    removeMedia();
  };
}

// Applies the theme now and again whenever the saved settings or the OS
// preference change, so Save switches it live. Until settings have loaded it
// leaves the pre-paint theme (and its localStorage mirror) alone, so a light
// user sees no dark flash. Returns a stop function.
export function startTheme({ api = defaultApi, matchMedia = globalThis.matchMedia?.bind(globalThis) } = {}) {
  const stopSystem = trackSystemTheme(api, matchMedia ?? (() => { throw new Error('no matchMedia'); }));
  let painted;
  const stopEffects = $effect.root(() => {
    $effect(() => {
      if (!settings.loaded) return;
      const resolved = resolveTheme(wantedTheme(), system.dark);
      applyTheme(resolved, resolveTheme(prefs().theme, system.dark));
      if (resolved !== painted) {
        painted = resolved;
        paintWindow(api, resolved);
      }
    });
  });
  return () => {
    stopEffects();
    stopSystem();
  };
}
