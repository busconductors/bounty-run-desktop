<script>
  // AI provider settings and API keys. The provider settings are part of the
  // draft; a key never is: it goes straight to the OS keyring and is not read
  // back. aiApi: { keyStatus, setKey, clearKey, test }.
  import Button from '../ui/Button.svelte';
  import Segmented from '../ui/Segmented.svelte';
  import Toggle from '../ui/Toggle.svelte';
  import { aiApi as defaultApi } from '../bridge/api.js';
  import { settings } from './store.svelte.js';

  let { draft = $bindable(), errors = {}, onopendoctor = undefined, aiApi = defaultApi } = $props();

  const PROVIDERS = [
    { id: 'venice', label: 'Venice' },
    { id: 'anthropic', label: 'Anthropic' },
    { id: 'openai', label: 'OpenAI-compatible' },
    { id: 'ollama', label: 'Ollama' },
  ];
  const MODELS = [
    { id: 'fast', label: 'Fast model' },
    { id: 'prose', label: 'Prose model' },
    { id: 'critical', label: 'Critical model' },
  ];

  let info = $state.raw(null);
  let key = $state('');
  let keyError = $state('');
  let result = $state('');
  let testError = $state('');
  let busy = $state(false);

  const messageOf = (e) => e?.cause?.message ?? e?.message ?? String(e);
  const provider = $derived(draft.ai.provider);
  // The test runs against the saved settings, so unsaved edits would mislead.
  const unsaved = $derived(JSON.stringify($state.snapshot(draft.ai)) !== JSON.stringify(settings.value?.ai));
  const keyState = $derived(
    !info
      ? '…'
      : info.keyringError
        ? `Keyring unavailable: ${info.keyringError}`
        : { keyring: 'Set (OS keyring)', env: 'From ANTHROPIC_API_KEY' }[info.source] ??
          (info.keyRequired ? 'Not set' : 'Not set (optional)'),
  );

  $effect(() => {
    const id = provider;
    info = null;
    key = '';
    keyError = '';
    result = '';
    testError = '';
    Promise.resolve(aiApi.keyStatus(id)).then(
      (next) => id === provider && (info = next),
      (e) => id === provider && (keyError = messageOf(e)),
    );
  });

  // Another provider's endpoint and model names do not carry over.
  async function choose(id) {
    draft.ai.endpoint = '';
    draft.ai.model = { fast: '', prose: '', critical: '' };
    try {
      const next = await aiApi.keyStatus(id);
      if (draft.ai.provider === id) draft.ai.model = { ...next.model };
    } catch {
      // The status line already reports it; Save fills the defaults.
    }
  }

  async function changeKey(call) {
    const id = provider;
    busy = true;
    keyError = '';
    try {
      const next = await call(id);
      if (id === provider) info = next;
    } catch (e) {
      keyError = messageOf(e);
    } finally {
      busy = false;
    }
  }

  function setKey() {
    const value = key;
    key = '';
    return changeKey((id) => aiApi.setKey(id, value));
  }

  async function test() {
    busy = true;
    result = '';
    testError = '';
    try {
      const r = await aiApi.test();
      result = `Connected: ${r.model} (${r.inputTokens} in, ${r.outputTokens} out tokens)`;
    } catch (e) {
      testError = messageOf(e);
    } finally {
      busy = false;
    }
  }
</script>

<div class="panel">
  <div class="field">
    <Toggle label="Enable AI features" bind:checked={draft.ai.enabled} />
    <p class="hint">AI output is a suggestion. Each run also needs its own permission before anything is sent.</p>
  </div>

  <div class="field">
    <span class="label">Provider</span>
    <Segmented options={PROVIDERS} bind:value={draft.ai.provider} label="Provider" onchange={choose} />
    {#if info?.notice}<p class="notice">{info.notice}</p>{/if}
    {#if errors['ai.provider']}<p class="error">{errors['ai.provider']}</p>{/if}
  </div>

  <label class="field">
    <span class="label">Endpoint</span>
    <input class="input mono" bind:value={draft.ai.endpoint} placeholder={info?.endpoint || ''} spellcheck="false" autocomplete="off" />
    {#if errors['ai.endpoint']}<span class="error">{errors['ai.endpoint']}</span>{/if}
  </label>

  {#each MODELS as m (m.id)}
    <label class="field">
      <span class="label">{m.label}</span>
      <input class="input mono" bind:value={draft.ai.model[m.id]} spellcheck="false" autocomplete="off" />
      {#if errors[`ai.model.${m.id}`]}<span class="error">{errors[`ai.model.${m.id}`]}</span>{/if}
    </label>
  {/each}
  {#if provider === 'venice'}
    <p class="hint">Keep a pinned Private model. Anonymized models let their vendor store what you send.</p>
  {/if}

  <label class="field">
    <span class="label">Token cap per run</span>
    <input class="input mono" type="number" min="1" bind:value={() => draft.ai.runCapTokens, (v) => (draft.ai.runCapTokens = v ?? 0)} />
    {#if errors['ai.runCapTokens']}<span class="error">{errors['ai.runCapTokens']}</span>{/if}
  </label>

  <div class="field">
    <Toggle label="Send request and response bodies" bind:checked={draft.ai.sendBodies} />
    <p class="hint">Off sends metadata only. Runs with unredacted evidence never send bodies.</p>
  </div>

  <div class="field">
    <span class="label">API key</span>
    <p class="status">{keyState}</p>
    <div class="row">
      <input class="input mono" type="password" aria-label="API key" bind:value={key} spellcheck="false" autocomplete="off" />
      <Button disabled={busy || !key.trim()} onclick={setKey}>Set key</Button>
      <Button variant="danger" disabled={busy || info?.source !== 'keyring'} onclick={() => changeKey(aiApi.clearKey)}>Clear key</Button>
    </div>
    {#if keyError}<p class="error" role="alert">{keyError}</p>{/if}
    <p class="hint">Stored in the OS keyring only, as soon as you press Set key.</p>
  </div>

  <div class="field">
    <div class="row"><Button disabled={busy || unsaved} onclick={test}>Test connection</Button></div>
    {#if unsaved}<p class="hint">Save first: the test uses the saved settings.</p>{/if}
    {#if result}<p class="status" role="status">{result}</p>{/if}
    {#if testError}<p class="error" role="alert">{testError}</p>{/if}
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
  .input { width: 100%; min-width: 0; height: var(--ctl-h); padding: 0 var(--s2); border: 1px solid var(--line-2); border-radius: var(--radius-ctl); background: var(--bg-0); color: var(--tx-hi); }
  .input:focus-visible { outline: 1px solid var(--red-400); outline-offset: 2px; }
  .row { display: flex; gap: var(--s2); width: 100%; }
  .hint, .error, .status, .notice { margin: 0; }
  .hint { color: var(--tx-lo); }
  .status { color: var(--tx-hi); overflow-wrap: anywhere; }
  .notice { color: var(--tx-mid); }
  .error { color: var(--sev-critical); overflow-wrap: anywhere; }
</style>
