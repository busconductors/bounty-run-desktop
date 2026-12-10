<script>
  // The submission draft of one finding. It drafts when opened; exporting and
  // marking submitted each happen only on their own click.
  // api: { draft(dir, fp, useCritical, redraft), exportMarkdown(dir, fp),
  // markSubmitted(dir, fp) }. Every field is model text, rendered as text.
  import Button from '../ui/Button.svelte';
  import { sanitizeText } from '../monitor/text.js';

  let { dir, fp, useCritical = false, api, onclose = undefined } = $props();

  let draft = $state.raw(null);
  let busy = $state(false);
  let error = $state('');
  let saved = $state('');
  let submitted = $state(false);

  const messageOf = (e) => sanitizeText(e?.cause?.message ?? e?.message ?? e);

  async function attempt(action) {
    busy = true;
    error = '';
    try {
      await action();
    } catch (e) {
      error = messageOf(e);
    } finally {
      busy = false;
    }
  }

  const load = (redraft) =>
    attempt(async () => {
      saved = '';
      draft = await api.draft(dir, fp, useCritical, redraft);
    });
  const exportDraft = () => attempt(async () => (saved = sanitizeText(await api.exportMarkdown(dir, fp))));
  const markSubmitted = () =>
    attempt(async () => {
      await api.markSubmitted(dir, fp);
      submitted = true;
    });
  load(false);

  const sections = $derived(
    draft
      ? [
          ['Summary', draft.summary],
          ['CVSS', draft.cvss_vector],
          ['Severity rationale', draft.severity_rationale],
          ['Impact', draft.impact],
          ['Remediation', draft.remediation],
        ]
      : [],
  );
</script>

<aside class="drawer" aria-label="Submission draft">
  <header class="head">
    <h2>Submission draft</h2>
    {#if draft}<span class="label">AI suggestion</span>{/if}
    <span class="spacer"></span>
    {#if onclose}<Button onclick={onclose}>Close</Button>{/if}
  </header>
  <div class="content">
    {#if error}<p class="error" role="alert">{error}</p>{/if}
    {#if !draft}
      {#if busy}<p class="note" role="status">Drafting…</p>{:else}<Button onclick={() => load(false)}>Try again</Button>{/if}
    {:else}
      <p class="note">
        <span>{draft.bodiesSent ? 'Request and response bodies were sent.' : 'Metadata only was sent.'}</span>
        <span>{sanitizeText(draft.model)}{draft.cached ? ' (stored draft)' : ''}</span>
      </p>
      <h3 class="title">{sanitizeText(draft.title)}</h3>
      {#each sections as [name, text] (name)}
        <h4>{name}</h4>
        <p>{sanitizeText(text)}</p>
      {/each}
      <h4>Steps to reproduce</h4>
      <ol>{#each draft.steps ?? [] as step, i (i)}<li>{sanitizeText(step)}</li>{/each}</ol>
      {#if draft.references?.length}
        <h4>References</h4>
        <ul>{#each draft.references as ref, i (i)}<li>{sanitizeText(ref)}</li>{/each}</ul>
      {/if}
    {/if}
  </div>
  {#if draft}
    <footer class="actions">
      <Button disabled={busy} onclick={exportDraft}>Export Markdown</Button>
      <Button disabled={busy} onclick={() => load(true)}>Redraft</Button>
      <Button disabled={busy || submitted} onclick={markSubmitted}>Mark submitted</Button>
      {#if saved}<span class="note" role="status">Saved to {saved}</span>{/if}
      {#if submitted}<span class="note" role="status">Marked submitted in the tracker.</span>{/if}
    </footer>
  {/if}
</aside>

<style>
  .drawer { position: absolute; inset: 0 0 0 auto; width: min(var(--field-w) * 2, 100%); display: flex; flex-direction: column; border-left: 1px solid var(--line-2); background: var(--bg-2); }
  .head, .actions { flex: none; display: flex; flex-wrap: wrap; align-items: center; gap: var(--s3); padding: var(--s2) var(--s3); }
  .head { border-bottom: 1px solid var(--line-1); }
  .actions { border-top: 1px solid var(--line-1); }
  .spacer { flex: 1; }
  h2, h4 { margin: 0; color: var(--tx-mid); font: var(--w-label) var(--fs-label)/var(--lh-label) var(--font-label); letter-spacing: var(--tr-label); text-transform: uppercase; }
  h4 { margin-top: var(--s3); }
  .label { padding: 0 var(--s1); border: 1px solid var(--sev-medium); border-radius: var(--radius-ctl); color: var(--tx); }
  .content { flex: 1; min-height: 0; overflow-y: auto; padding: var(--s3); user-select: text; overflow-wrap: anywhere; }
  .title { margin: var(--s2) 0 0; color: var(--tx-hi); }
  p, ol, ul { margin: var(--s1) 0 0; color: var(--tx); }
  .note { color: var(--tx-mid); }
  .error { color: var(--st-failed); }
</style>
