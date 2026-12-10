<script>
  // Tools & engine: read-only engine facts plus the extra tool directories
  // that are prepended to PATH for scans and Doctor checks.
  import { onMount } from 'svelte';
  import Button from '../ui/Button.svelte';
  import { launchApi, settingsApi } from '../bridge/api.js';

  let {
    draft = $bindable(),
    errors = {},
    onopendoctor = undefined,
    settingsApiProp = settingsApi,
    launchApiProp = launchApi,
  } = $props();

  let info = $state(null);
  let infoError = $state('');
  let engineVersion = $state('');
  let versionError = $state('');

  onMount(() => {
    settingsApiProp.info().then((v) => { info = v; }, (e) => { infoError = e?.message ?? String(e); });
    launchApiProp.version().then(
      (v) => { engineVersion = v?.engine_version ?? ''; },
      (e) => { versionError = e?.message ?? String(e); },
    );
  });

  const dirs = $derived(draft.paths.toolDirs);
  const suggestions = $derived((info?.suggestedToolDirs ?? []).filter((d) => !dirs.includes(d)));

  const addDir = (d = '') => { draft.paths.toolDirs = [...draft.paths.toolDirs, d]; };
  const removeDir = (i) => { draft.paths.toolDirs = draft.paths.toolDirs.filter((_, j) => j !== i); };
  const tilde = (d) => d.replace(/^\/(?:home|Users)\/[^/]+(?=\/|$)/, '~');
</script>

<div class="panel">
  <dl class="facts">
    <dt>Engine</dt>
    <dd class="mono">
      {#if info?.engineBin}{info.engineBin}
      {:else if info?.engineError}<span class="error">{info.engineError}</span>
      {:else if infoError}<span class="error">{infoError}</span>
      {:else}…{/if}
    </dd>
    <dt>Engine version</dt>
    <dd class="mono">
      {#if engineVersion}{engineVersion}
      {:else if versionError}<span class="error">{versionError}</span>
      {:else}…{/if}
    </dd>
    <dt>App version</dt>
    <dd class="mono">{info?.appVersion ?? '…'}</dd>
    <dt>Settings file</dt>
    <dd class="mono">{info ? info.configPath || '(in memory, not saved)' : '…'}</dd>
  </dl>

  <div class="field">
    <span class="label" id="td-label">Extra tool directories</span>
    <div class="list" role="group" aria-labelledby="td-label">
      {#each dirs as _, i (i)}
        <div class="row">
          <input class="input mono" type="text" aria-label={`Tool directory ${i + 1}`} placeholder="/absolute/path" autocomplete="off" spellcheck="false" bind:value={draft.paths.toolDirs[i]} />
          <Button onclick={() => removeDir(i)}>Remove{' '}<span class="sr">directory {i + 1}</span></Button>
        </div>
      {/each}
    </div>
    <div class="row">
      <Button onclick={() => addDir()}>Add directory</Button>
      {#each suggestions as d (d)}
        <button type="button" class="quick" aria-label={`Add ${d}`} onclick={() => addDir(d)}>Add {tilde(d)}</button>
      {/each}
    </div>
    {#if errors['paths.toolDirs']}<p class="error">{errors['paths.toolDirs']}</p>{/if}
    <p class="hint">Prepended to PATH for scans and Doctor checks. Applies to the next scan; running scans are unchanged.</p>
  </div>

  <div class="row">
    <Button onclick={() => onopendoctor?.()}>Open Doctor</Button>
  </div>
</div>

<style>
  .panel { display: flex; flex-direction: column; gap: var(--s4); max-width: var(--field-w); min-width: 0; }
  .facts { display: grid; grid-template-columns: max-content 1fr; gap: var(--s2) var(--s4); margin: 0; }
  .facts dt {
    color: var(--tx-mid);
    font: var(--w-label) var(--fs-label)/var(--lh-label) var(--font-label);
    letter-spacing: var(--tr-label);
    text-transform: uppercase;
  }
  .facts dd { margin: 0; color: var(--tx-hi); min-width: 0; overflow-wrap: anywhere; user-select: text; }
  .mono { font: var(--w-body) var(--fs-mono)/var(--lh-mono) var(--font-mono); }
  .field { display: flex; flex-direction: column; align-items: flex-start; gap: var(--s2); min-width: 0; width: 100%; }
  .label {
    color: var(--tx-mid);
    font: var(--w-label) var(--fs-label)/var(--lh-label) var(--font-label);
    letter-spacing: var(--tr-label);
    text-transform: uppercase;
  }
  .list { display: flex; flex-direction: column; gap: var(--s2); width: 100%; }
  .row { display: flex; flex-wrap: wrap; gap: var(--s2); width: 100%; align-items: center; }
  .list .row { flex-wrap: nowrap; }
  .input {
    flex: 1;
    min-width: 0;
    min-height: var(--ctl-h);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--line-2);
    border-radius: var(--radius-ctl);
    background: var(--bg-0);
    color: var(--tx-hi);
    user-select: text;
    transition: border-color var(--t-fast) var(--ease);
  }
  .input:hover { border-color: var(--line-3); }
  .input:focus-visible { border-color: var(--red-400); outline: none; }
  .input::placeholder { color: var(--tx-off); }
  .quick {
    min-height: var(--ctl-h);
    padding: 0 var(--s3);
    border: 1px solid var(--line-2);
    border-radius: var(--radius-ctl);
    background: transparent;
    color: var(--tx);
    font: var(--w-label) var(--fs-label)/var(--lh-label) var(--font-label);
    letter-spacing: var(--tr-label);
    text-transform: uppercase;
    cursor: pointer;
  }
  .quick:hover { background: var(--bg-3); color: var(--tx-hi); }
  .hint, .error { margin: 0; }
  .hint { color: var(--tx-lo); }
  .error { color: var(--sev-critical); }
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip-path: inset(50%); white-space: nowrap; }
</style>
