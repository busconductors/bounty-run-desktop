<script>
  // The exact command the launch spawns (from catalog Preview, which uses the
  // same builder as StartRun). Read-only; secrets are never in it, only the
  // names of the environment variables that carry them.
  import Checkbox from '../ui/Checkbox.svelte';
  import { sanitizeText } from '../monitor/text.js';
  import { shellQuote } from './model.svelte.js';

  // changes (catalog.Change) turns on diff mode: each field is shown before and
  // after with a tick; selected maps a field to whether it is applied.
  let { argv = [], envNames = [], runDir = '', changes = [], selected = $bindable({}) } = $props();

  const lines = (list) => (list.length ? list.map(sanitizeText).join('\n') : '(none)');
</script>

{#if changes.length}
  <ul class="diff" aria-label="Proposed changes">
    {#each changes as c (c.field)}
      <li class:raises={c.raises} data-change={c.field}>
        <Checkbox label={`Apply ${c.label}`} bind:checked={selected[c.field]} />
        <span class="field">{c.label}</span>
        <pre class="before">{lines(c.before)}</pre>
        <span aria-hidden="true">→</span>
        <pre class="after">{lines(c.after)}</pre>
        {#if c.raises}<span class="why">⚠ Raises: {sanitizeText(c.why)}</span>{/if}
      </li>
    {/each}
  </ul>
{/if}

<div class="preview">
  <pre class="argv">{argv.map(shellQuote).join(' ')}</pre>
  {#if envNames.length}
    <p class="env">
      <span class="key">env</span>
      {#each envNames as name, i (i)}<span class="name">{name}</span>{/each}
      <span class="hint">values hidden</span>
    </p>
  {/if}
  {#if runDir}
    <p class="env"><span class="key">run dir</span><span class="name">{runDir}</span><span class="hint">stamp set at launch</span></p>
  {/if}
</div>

<style>
  .diff { margin: 0 0 var(--s2); padding: 0; list-style: none; }
  .diff li { display: grid; grid-template-columns: auto var(--col-meta-key) minmax(0, 1fr) auto minmax(0, 1fr); align-items: start; gap: var(--s1) var(--s2); padding: var(--s2); border-bottom: 1px solid var(--line-1); }
  .diff li.raises { border: 1px solid var(--sev-medium); background: var(--sev-medium-tint); }
  .field { color: var(--tx-mid); }
  .before, .after { margin: 0; font: var(--w-body) var(--fs-mono)/var(--lh-mono) var(--font-mono); white-space: pre-wrap; overflow-wrap: anywhere; user-select: text; }
  .before { color: var(--tx-lo); }
  .after { color: var(--tx-hi); }
  .why { grid-column: 2 / -1; color: var(--tx); }
  .preview { border: 1px solid var(--line-2); border-radius: var(--radius-ctl); background: var(--bg-0); }
  .argv {
    margin: 0;
    padding: var(--s3);
    color: var(--tx);
    font: var(--w-body) var(--fs-mono)/var(--lh-mono) var(--font-mono);
    white-space: pre-wrap;
    word-break: break-all;
    user-select: text;
  }
  .env {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--s2);
    margin: 0;
    padding: var(--s1) var(--s3);
    border-top: 1px solid var(--line-1);
    font: var(--w-body) var(--fs-mono)/var(--lh-mono) var(--font-mono);
  }
  .key { color: var(--tx-mid); font: var(--w-label) var(--fs-micro)/var(--lh-micro) var(--font-label); letter-spacing: var(--tr-micro); text-transform: uppercase; }
  .name { color: var(--tx); user-select: text; }
  .hint { color: var(--tx-lo); }
</style>
