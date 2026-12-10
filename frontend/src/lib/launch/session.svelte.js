// The Launch form for this app session: in memory only, gone on quit.
import { createForm, applyDefaults } from './model.svelte.js';
import { settingsApi } from '../bridge/api.js';
import { settings } from '../settings/store.svelte.js';

export const sessionForm = createForm();

let seeded = false;

// Applies the saved launch defaults to the session form, at most once per app
// session, and only while the form is untouched (no target, no stages chosen,
// i.e. before the Launch form first mounted). The Launch view calls this once
// settings have loaded and before it renders the form, so the form's preset
// logic then picks the stages. Returns true when it seeded.
//
// dataSettings (settings.data) carries the one-shot "refresh IP-intel on the
// next run" flag: when on, the Launch checkbox is pre-checked, visible in the
// form and the argv preview. It is applied even if the form was already touched.
export function seedSessionForm(launchDefaults, dataSettings) {
  if (seeded || !launchDefaults) return false;
  seeded = true;
  const touched = sessionForm.target !== '' || sessionForm.enabled.length > 0;
  if (!touched) applyDefaults(sessionForm, launchDefaults);
  if (dataSettings?.refreshIPIntelNextRun) sessionForm.refreshIPIntel = true;
  return !touched;
}

// Called by Settings after a successful save: a flag saved on mid-session
// pre-checks the Launch form too (seeding only happens once per session).
export function applySavedDataFlag(saved) {
  if (saved?.data?.refreshIPIntelNextRun) sessionForm.refreshIPIntel = true;
}

// Called after a successful Launch start. If the request refreshed IP-intel
// and the one-shot setting was on, turn the setting and the form checkbox off.
// A failure to clear is ignored: it must never break the launch.
export async function consumeRefreshFlag(request, api = settingsApi) {
  if (!request?.options?.RefreshIPIntel || !settings.value?.data?.refreshIPIntelNextRun) return;
  sessionForm.refreshIPIntel = false;
  try {
    await api.clearRefreshIPIntel();
    settings.value = { ...settings.value, data: { ...settings.value.data, refreshIPIntelNextRun: false } };
  } catch (e) {
    console.warn('could not clear refresh-ipintel flag', e);
  }
}

// Test helper: allow seeding again.
export function resetSessionSeed() {
  seeded = false;
}
