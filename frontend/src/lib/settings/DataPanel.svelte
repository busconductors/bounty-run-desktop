<script>
  // Data: the outputs root (read-only; set by $BOUNTY_OUTPUTS) and the
  // one-shot "refresh IP-intel feeds" flag that pre-checks the Launch form.
  import { onMount } from 'svelte';
  import Button from '../ui/Button.svelte';
  import Checkbox from '../ui/Checkbox.svelte';
  import { settingsApi } from '../bridge/api.js';

  let { draft = $bindable(), errors = {}, onopendoctor = undefined, settingsApiProp = settingsApi } = $props();

  let root = $state('');
  let infoError = $state('');
  let openError = $state('');

  onMount(() => {
    settingsApiProp.info().then((v) => { root = v?.outputsRoot ?? ''; }, (e) => { infoError = e?.message ?? String(e); });
  });

  async function openFolder() {
    openError = '';
    try {
      await settingsApiProp.openOutputs();
    } catch (e) {
      openError = e?.cause?.message ?? e?.message ?? String(e);
    }
  }
</script>

<div class="panel">
  <div class="field">
    <span class="label">Outputs root</span>
    <p class="mono root">
      {#if root}{root}{:else if infoError}<span class="error">{infoError}</span>{:else}…{/if}
    </p>
    <div class="row"><Button onclick={openFolder}>Open folder</Button></div>
    {#if openError}<p class="error" role="alert">{openError}</p>{/if}
    <p class="hint">Set $BOUNTY_OUTPUTS before starting the app to change it. The findings tracker DB and IP-intel cache live here.</p>
  </div>

  <div class="field">
    <Checkbox label="Refresh IP-intel feeds on the next run" bind:checked={draft.data.refreshIPIntelNextRun} />
    {#if errors['data.refreshIPIntelNextRun']}<p class="error">{errors['data.refreshIPIntelNextRun']}</p>{/if}
    <p class="hint">Applies once: it pre-checks the Launch option, then turns itself off after a scan starts.</p>
  </div>
</div>

<style>
  .panel { display: flex; flex-direction: column; gap: var(--s4); max-width: var(--field-w); min-width: 0; }
  .field { display: flex; flex-direction: column; align-items: flex-start; gap: var(--s2); min-width: 0; width: 100%; }
  .label {
    color: var(--tx-mid);
    font: var(--w-label) var(--fs-label)/var(--lh-label) var(--font-label);
    letter-spacing: var(--tr-label);
    text-transform: uppercase;
  }
  .mono { font: var(--w-body) var(--fs-mono)/var(--lh-mono) var(--font-mono); }
  .root { margin: 0; color: var(--tx-hi); overflow-wrap: anywhere; user-select: text; }
  .row { display: flex; gap: var(--s2); }
  .hint, .error { margin: 0; }
  .hint { color: var(--tx-lo); }
  .error { color: var(--sev-critical); }
</style>
