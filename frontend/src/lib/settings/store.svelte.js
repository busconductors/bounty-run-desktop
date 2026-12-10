// Persisted settings, loaded once at startup and shared by every screen.
// A failed load leaves value null so callers fall back to built-in defaults.
import { settingsApi } from '../bridge/api.js';

const FALLBACK_PREFS = Object.freeze({ density: 'comfortable', pdfTheme: 'light', theme: 'dark' });

export const settings = $state({ loaded: false, value: null, error: '' });

const messageOf = (e) => e?.cause?.message ?? e?.message ?? String(e);

let pending = null;

// Loads once; later calls return the same promise. Never rejects.
export function loadSettings(api = settingsApi) {
  if (settings.loaded) return Promise.resolve(settings);
  pending ??= (async () => {
    try {
      settings.value = await api.get();
      settings.error = '';
    } catch (e) {
      settings.value = null;
      settings.error = messageOf(e);
    } finally {
      settings.loaded = true;
    }
    return settings;
  })();
  return pending;
}

// Records a value the backend just persisted (Save or Reset).
export function applySaved(value) {
  settings.value = value;
  settings.error = '';
  settings.loaded = true;
}

export const prefs = () => settings.value?.app ?? FALLBACK_PREFS;

// Test helper: forget everything so the next loadSettings hits the api.
export function resetSettingsStore() {
  settings.loaded = false;
  settings.value = null;
  settings.error = '';
  pending = null;
}
