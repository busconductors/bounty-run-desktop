<script>
  // Paste a programme policy, see what it would change field by field, and
  // apply what is ticked to the form. A change that raises how hard or how far
  // the scan goes starts unticked. Nothing is saved or launched here, and the
  // pasted text and any header in it live only in this component and the form.
  // api: { parsePolicy(request, text), preview(request) }.
  import Button from '../ui/Button.svelte';
  import { sanitizeText } from '../monitor/text.js';
  import ArgvPreview from './ArgvPreview.svelte';
  import { applyChanges, buildRequest } from './model.svelte.js';

  let { api, form, onclose } = $props();

  let text = $state('');
  let busy = $state(false);
  let error = $state('');
  let result = $state.raw(null);
  let selected = $state({});
  let preview = $state.raw(null);
  let seq = 0; // only orders preview answers

  const messageOf = (e) => sanitizeText(e?.cause?.message ?? e?.message ?? e);
  const changes = $derived(result?.changes ?? []);
  const chosen = $derived(changes.filter((c) => selected[c.field]));

  async function read() {
    busy = true;
    error = '';
    result = null;
    try {
      const next = await api.parsePolicy(buildRequest(form), text);
      selected = Object.fromEntries((next.changes ?? []).map((c) => [c.field, !c.raises]));
      result = next;
    } catch (e) {
      error = messageOf(e);
    } finally {
      busy = false;
    }
  }

  // The command shown is the form with exactly the ticked changes.
  $effect(() => {
    if (!result) return;
    const draft = $state.snapshot(form);
    applyChanges(draft, chosen);
    const request = buildRequest(draft);
    const mine = ++seq;
    preview = null;
    Promise.resolve(api.preview(request)).then(
      (p) => mine === seq && (preview = p),
      (e) => mine === seq && (error = messageOf(e)),
    );
  });

  function apply() {
    applyChanges(form, chosen);
    onclose();
  }
</script>

<div class="dialog" role="dialog" aria-label="Paste program policy">
  <header class="head">
    <h2>Program policy</h2>
    <span class="label">AI suggestion</span>
    <span class="spacer"></span>
    <Button onclick={onclose}>Close</Button>
  </header>
  <p class="note">The pasted text is sent to your AI provider. Header values from it stay in this form only.</p>
  <textarea class="input" rows="8" aria-label="Program policy" spellcheck="false" bind:value={text}></textarea>
  <Button disabled={busy || !text.trim()} onclick={read}>{busy ? 'Reading…' : 'Read policy'}</Button>
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if result}
    {#each result.errors ?? [] as e, i (i)}<p class="error">{sanitizeText(`${e.field}: ${e.message}`)}</p>{/each}
    {#if changes.length === 0}
      <p class="note">The policy changes nothing in this form.</p>
    {:else}
      <ArgvPreview {changes} bind:selected argv={preview?.argv ?? []} envNames={preview?.env_names ?? []} />
      <Button variant="primary" disabled={chosen.length === 0} onclick={apply}>Apply to form</Button>
    {/if}
  {/if}
</div>

<style>
  .dialog { position: fixed; inset: var(--s4); z-index: 10; display: flex; flex-direction: column; align-items: flex-start; gap: var(--s2); overflow: auto; padding: var(--s4); border: 1px solid var(--line-3); background: var(--bg-2); }
  .dialog > :global(*) { flex: none; }
  .dialog > :global(.diff), .dialog > :global(.preview) { align-self: stretch; }
  .head { display: flex; align-self: stretch; align-items: center; gap: var(--s3); }
  .spacer { flex: 1; }
  h2 { margin: 0; color: var(--tx-hi); font: var(--w-label) var(--fs-label)/var(--lh-label) var(--font-label); letter-spacing: var(--tr-label); text-transform: uppercase; }
  .label { padding: 0 var(--s1); border: 1px solid var(--sev-medium); border-radius: var(--radius-ctl); color: var(--tx); }
  .input { align-self: stretch; padding: var(--s2); border: 1px solid var(--line-2); border-radius: var(--radius-ctl); background: var(--bg-0); color: var(--tx-hi); font: var(--w-body) var(--fs-body)/var(--lh-body) var(--font-body); resize: vertical; user-select: text; }
  .note, .error { margin: 0; }
  .note { color: var(--tx-mid); }
  .error { color: var(--sev-critical); }
</style>
