<script>
  // App preferences: the defaults new screens start with. The per-screen
  // density toggle stays a session override and is not persisted.
  import Segmented from '../ui/Segmented.svelte';

  let { draft = $bindable(), errors = {}, onopendoctor = undefined } = $props();

  const DENSITY = [
    { id: 'comfortable', label: 'Comfortable' },
    { id: 'compact', label: 'Compact' },
  ];
  const THEMES = [
    { id: 'light', label: 'Light' },
    { id: 'dark', label: 'Dark' },
  ];
</script>

<div class="panel">
  <div class="field">
    <span class="label">Default table density</span>
    <Segmented options={DENSITY} bind:value={draft.app.density} label="Default table density" />
    {#if errors['app.density']}<p class="error">{errors['app.density']}</p>{/if}
  </div>

  <div class="field">
    <span class="label">Default PDF theme</span>
    <Segmented options={THEMES} bind:value={draft.app.pdfTheme} label="Default PDF theme" />
    {#if errors['app.pdfTheme']}<p class="error">{errors['app.pdfTheme']}</p>{/if}
  </div>

  <p class="hint">The app theme is dark-only, and reduced motion follows the OS.</p>
</div>

<style>
  .panel { display: flex; flex-direction: column; gap: var(--s4); max-width: var(--field-w); }
  .field { display: flex; flex-direction: column; align-items: flex-start; gap: var(--s2); min-width: 0; }
  .label {
    color: var(--tx-mid);
    font: var(--w-label) var(--fs-label)/var(--lh-label) var(--font-label);
    letter-spacing: var(--tr-label);
    text-transform: uppercase;
  }
  .hint, .error { margin: 0; }
  .hint { color: var(--tx-lo); }
  .error { color: var(--sev-critical); }
</style>
