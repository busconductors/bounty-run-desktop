<script>
  // Launch defaults: what the Launch form starts with. They only pre-fill the
  // form; the Launch form stays the one launch path. Credentials are never
  // stored here: proxy userinfo is rejected on save, headers have no field.
  import Checkbox from '../ui/Checkbox.svelte';
  import Segmented from '../ui/Segmented.svelte';
  import { PRESET_LABELS, SEVERITIES, TIERS, TIER_GLYPH, toggleSeverity } from '../launch/model.svelte.js';

  let { draft = $bindable(), errors = {}, onopendoctor = undefined } = $props();

  const PRESETS = ['quick', 'standard', 'deep'].map((id) => ({ id, label: PRESET_LABELS[id] }));
  const TIER_OPTIONS = TIERS.map((id) => ({ id, label: id, glyph: TIER_GLYPH[id] }));
  const TIER_NOTE = {
    passive: 'Passive: reads public sources only; nothing is sent to the target.',
    active: 'Active: probes the target with normal requests (crawling, fingerprinting, templates).',
    intrusive: 'Intrusive (default): everything, including port scans and injection tests.',
  };

  const L = $derived(draft.launch);
  const err = (key) => errors[`launch.${key}`];

  // Number inputs keep the text being typed; the draft holds the number.
  // Empty means the engine default (0, or null for Retries).
  let typed = $state({});
  const parse = (key, text) => {
    const t = text.trim();
    if (t === '') return key === 'Retries' ? null : 0;
    const ok = key === 'RateLimit' ? /^\d+(\.\d+)?$/.test(t) : /^\d{1,9}$/.test(t);
    return ok ? Number(t) : undefined;
  };
  const fromDraft = (key) => (L[key] == null || L[key] === 0 && key !== 'Retries' ? '' : String(L[key]));
  const numText = (key) => (key in typed && parse(key, typed[key]) === (L[key] ?? (key === 'Retries' ? null : 0)) ? typed[key] : fromDraft(key));
  const invalid = (key) => key in typed && parse(key, typed[key]) === undefined;
  function setNum(key, text) {
    typed[key] = text;
    const v = parse(key, text);
    if (v !== undefined) L[key] = v;
  }

  const hasSeverity = (sev) => (L.NucleiSeverity ?? '').split(',').includes(sev);
</script>

<div class="panel">
  <div class="field">
    <span class="label">Preset</span>
    <Segmented options={PRESETS} bind:value={L.Preset} label="Preset" />
  </div>

  <div class="field">
    <span class="label">Intensity ceiling</span>
    <Segmented options={TIER_OPTIONS} bind:value={L.Intensity} label="Intensity ceiling" />
    <p class="hint" data-testid="tier-note">{TIER_NOTE[L.Intensity] ?? ''}</p>
    {#if err('Intensity')}<p class="error">{err('Intensity')}</p>{/if}
  </div>

  <div class="field">
    <label class="label" for="ld-proxy">Proxy</label>
    <input id="ld-proxy" class="input mono" type="text" placeholder="http://127.0.0.1:8080" autocomplete="off" spellcheck="false" bind:value={L.Proxy} />
    <p class="hint">No credentials — enter user:pass per run on Launch.</p>
    {#if err('Proxy')}<p class="error">{err('Proxy')}</p>{/if}
  </div>

  <div class="field">
    <label class="label" for="ld-ua">User agent</label>
    <input id="ld-ua" class="input mono" type="text" spellcheck="false" bind:value={L.UserAgent} />
    {#if err('UserAgent')}<p class="error">{err('UserAgent')}</p>{/if}
  </div>

  <div class="pair">
    {#each [['RateLimit', 'Rate limit (req/s)', 'ld-rate', 'none'], ['Threads', 'Threads', 'ld-threads', 'default'], ['Timeout', 'Timeout (s)', 'ld-timeout', 'default']] as [key, label, id, ph] (key)}
      <div class="field">
        <label class="label" for={id}>{label}</label>
        <input {id} class="input mono" type="text" inputmode="decimal" placeholder={ph} autocomplete="off" value={numText(key)} oninput={(e) => setNum(key, e.currentTarget.value)} />
        {#if invalid(key)}<p class="error">Enter a number, or leave empty for the default.</p>{/if}
        {#if err(key)}<p class="error">{err(key)}</p>{/if}
      </div>
    {/each}
  </div>

  <div class="field">
    <label class="label" for="ld-wordlist">Wordlist</label>
    <input id="ld-wordlist" class="input mono" type="text" placeholder="/absolute/path" spellcheck="false" bind:value={L.Wordlist} />
    {#if err('Wordlist')}<p class="error">{err('Wordlist')}</p>{/if}
  </div>

  <div class="field">
    <label class="label" for="ld-resolvers">Resolvers</label>
    <input id="ld-resolvers" class="input mono" type="text" placeholder="/absolute/path" spellcheck="false" bind:value={L.Resolvers} />
    {#if err('Resolvers')}<p class="error">{err('Resolvers')}</p>{/if}
  </div>

  <div class="field">
    <label class="label" for="ld-dns-rate">DNS rate</label>
    <div class="row">
      <input id="ld-dns-rate" class="input mono short" type="text" inputmode="numeric" placeholder="default" autocomplete="off" value={numText('DNSRate')} oninput={(e) => setNum('DNSRate', e.currentTarget.value)} />
      <button type="button" class="quick" onclick={() => { typed.DNSRate = '300'; L.DNSRate = 300; }}>VPN profile</button>
    </div>
    <p class="hint">VPN profile sets 300 queries per second.</p>
    {#if invalid('DNSRate')}<p class="error">Enter a whole number, or leave empty for the default.</p>{/if}
    {#if err('DNSRate')}<p class="error">{err('DNSRate')}</p>{/if}
  </div>

  <div class="pair">
    {#each [['MaxHosts', 'Max hosts', 'ld-max-hosts'], ['MaxParamURLs', 'Max param URLs', 'ld-max-param-urls'], ['NucleiC', 'Nuclei concurrency', 'ld-nuclei-c'], ['NucleiTimeout', 'Nuclei timeout (s)', 'ld-nuclei-timeout']] as [key, label, id] (key)}
      <div class="field">
        <label class="label" for={id}>{label}</label>
        <input {id} class="input mono" type="text" inputmode="numeric" placeholder="default" autocomplete="off" value={numText(key)} oninput={(e) => setNum(key, e.currentTarget.value)} />
        {#if invalid(key)}<p class="error">Enter a whole number, or leave empty for the default.</p>{/if}
        {#if err(key)}<p class="error">{err(key)}</p>{/if}
      </div>
    {/each}
  </div>

  <div class="field">
    <span class="label" id="ld-sev">Nuclei severity</span>
    <div class="sevs" role="group" aria-labelledby="ld-sev">
      {#each SEVERITIES as sev (sev)}
        <span class="sev">
          <Checkbox label={`Severity ${sev}`} checked={hasSeverity(sev)} onchange={(on) => (L.NucleiSeverity = toggleSeverity(L.NucleiSeverity, sev, on))} />
          {sev}
        </span>
      {/each}
    </div>
    <p class="hint">None checked means the engine default.</p>
    {#if err('NucleiSeverity')}<p class="error">{err('NucleiSeverity')}</p>{/if}
  </div>

  <div class="pair">
    <div class="field">
      <label class="label" for="ld-retries">Retries</label>
      <input id="ld-retries" class="input mono" type="text" inputmode="numeric" placeholder="engine default" autocomplete="off" value={numText('Retries')} oninput={(e) => setNum('Retries', e.currentTarget.value)} />
      <p class="hint">Empty uses the engine default; 0 means no retries.</p>
      {#if invalid('Retries')}<p class="error">Enter a whole number, or leave empty for the default.</p>{/if}
      {#if err('Retries')}<p class="error">{err('Retries')}</p>{/if}
    </div>
    <div class="field">
      <label class="label" for="ld-evidence-max">Evidence max body (bytes)</label>
      <input id="ld-evidence-max" class="input mono" type="text" inputmode="numeric" placeholder="default" autocomplete="off" value={numText('EvidenceMaxBody')} oninput={(e) => setNum('EvidenceMaxBody', e.currentTarget.value)} />
      {#if invalid('EvidenceMaxBody')}<p class="error">Enter a whole number, or leave empty for the default.</p>{/if}
      {#if err('EvidenceMaxBody')}<p class="error">{err('EvidenceMaxBody')}</p>{/if}
    </div>
  </div>

  <div class="field">
    <span class="check">
      <Checkbox label="Track findings" checked={!L.NoTrack} onchange={(on) => (L.NoTrack = !on)} />
      Track findings across runs
    </span>
    {#if err('NoTrack')}<p class="error">{err('NoTrack')}</p>{/if}
  </div>

  <div class="pair">
    <div class="field">
      <label class="label" for="ld-prepared-by">Prepared by</label>
      <input id="ld-prepared-by" class="input" type="text" autocomplete="off" bind:value={L.PreparedBy} />
      {#if err('PreparedBy')}<p class="error">{err('PreparedBy')}</p>{/if}
    </div>
    <div class="field">
      <label class="label" for="ld-team">Team</label>
      <input id="ld-team" class="input" type="text" autocomplete="off" bind:value={L.Team} />
      {#if err('Team')}<p class="error">{err('Team')}</p>{/if}
    </div>
  </div>
</div>

<style>
  .panel { display: flex; flex-direction: column; gap: var(--s4); max-width: var(--field-w); }
  .pair { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: var(--s3) var(--s4); }
  .field { display: flex; flex-direction: column; align-items: flex-start; gap: var(--s2); min-width: 0; }
  .label {
    color: var(--tx-mid);
    font: var(--w-label) var(--fs-label)/var(--lh-label) var(--font-label);
    letter-spacing: var(--tr-label);
    text-transform: uppercase;
  }
  .input {
    width: 100%;
    min-height: var(--ctl-h);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--line-2);
    border-radius: var(--radius-ctl);
    background: var(--bg-0);
    color: var(--tx-hi);
    font: var(--w-body) var(--fs-body)/var(--lh-body) var(--font-body);
    user-select: text;
    transition: border-color var(--t-fast) var(--ease);
  }
  .input:hover { border-color: var(--line-3); }
  .input:focus-visible { border-color: var(--red-400); outline: none; }
  .input::placeholder { color: var(--tx-off); }
  .input.mono { font: var(--w-body) var(--fs-mono)/var(--lh-mono) var(--font-mono); }
  .short { width: var(--field-w); max-width: 100%; }
  .row { display: flex; gap: var(--s2); width: 100%; align-items: center; }
  .quick {
    min-height: var(--ctl-h);
    padding: 0 var(--s3);
    border: 1px solid var(--line-2);
    border-radius: var(--radius-ctl);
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
  .sevs { display: flex; flex-wrap: wrap; gap: var(--s3); }
  .sev, .check { display: inline-flex; align-items: center; gap: var(--s2); color: var(--tx); }
</style>
