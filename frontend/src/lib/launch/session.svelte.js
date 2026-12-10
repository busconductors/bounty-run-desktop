// The Launch form for this app session: in memory only, gone on quit.
import { createForm, applyDefaults } from './model.svelte.js';

export const sessionForm = createForm();

let seeded = false;

// Applies the saved launch defaults to the session form, at most once per app
// session, and only while the form is untouched (no target, no stages chosen,
// i.e. before the Launch form first mounted). The Launch view calls this once
// settings have loaded and before it renders the form, so the form's preset
// logic then picks the stages. Returns true when it seeded.
export function seedSessionForm(launchDefaults) {
  if (seeded || !launchDefaults) return false;
  seeded = true;
  if (sessionForm.target !== '' || sessionForm.enabled.length > 0) return false;
  applyDefaults(sessionForm, launchDefaults);
  return true;
}

// Test helper: allow seeding again.
export function resetSessionSeed() {
  seeded = false;
}
