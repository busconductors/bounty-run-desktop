<script>
  // What changed between two runs of one target, as the engine computes it; no
  // AI is involved. Every value is engine output, rendered as text.
  // dirs: the two run dirs in either order. api: { diff(a, b) -> { target_a,
  // new[], resolved[], persisting[], severity_changed[] },
  // draftRetest(a, b) -> { markdown, path } }. The letter is the one AI action
  // here; consentApi (see ConsentBar) allows it for each of the two runs.
  import ConsentBar from '../ai/ConsentBar.svelte';
  import Button from '../ui/Button.svelte';
  import { sanitizeText } from '../monitor/text.js';

  let { dirs, api, consentApi = undefined, onclose } = $props();

  const BUCKETS = [
    { id: 'new', label: 'New' },
    { id: 'resolved', label: 'Resolved' },
    { id: 'severity_changed', label: 'Severity changed' },
    { id: 'persisting', label: 'Persisting' },
  ];
  const stamp = (dir) => String(dir).split(/[\\/]/).filter(Boolean).at(-1) ?? '';
  // Older first: the backend orders them the same way.
  const ordered = $derived([...dirs].sort((a, b) => stamp(a).localeCompare(stamp(b), 'en', { numeric: true })));
  const messageOf = (e) => sanitizeText(e?.cause?.message ?? e?.message ?? e);

  let diff = $state.raw(null);
  let error = $state('');
  let letter = $state.raw(null);
  let letterError = $state('');
  let drafting = $state(false);

  $effect(() => {
    const [a, b] = dirs;
    diff = null;
    error = '';
    letter = null;
    letterError = '';
    drafting = false;
    let live = true;
    api.diff(a, b).then(
      (next) => live && (diff = next),
      (e) => live && (error = messageOf(e)),
    );
    return () => {
      live = false;
    };
  });

  async function draftRetest() {
    if (drafting) return;
    const target = dirs;
    drafting = true;
    letterError = '';
    try {
      const next = await api.draftRetest(...target);
      if (dirs === target) letter = next;
    } catch (e) {
      if (dirs === target) letterError = messageOf(e);
    } finally {
      if (dirs === target) drafting = false;
    }
  }
</script>

<section class="pane diff" aria-label="Run comparison">
  <div class="pane-head">
    <h2 class="pane-title">Compare</h2>
    <span class="pane-count">{diff ? `${sanitizeText(diff.target_b || diff.target_a)} · ` : ''}{sanitizeText(stamp(ordered[0]))} → {sanitizeText(stamp(ordered[1]))}</span>
    <span class="pane-spacer"></span>
    <span class="close"><Button onclick={onclose}>Close</Button></span>
  </div>
  <div class="body">
    {#if error}
      <p class="error" role="alert">Could not compare: {error}</p>
    {:else if !diff}
      <p class="note">Comparing…</p>
    {:else}
      <div class="retest">
        {#if consentApi}
          {#each ordered as dir, i (dir)}
            <div class="consent">
              <span class="which">{i ? 'Newer' : 'Older'} run {sanitizeText(stamp(dir))}</span>
              <ConsentBar {dir} api={consentApi} />
            </div>
          {/each}
        {/if}
        <div class="actions">
          <Button disabled={drafting} onclick={draftRetest} title="Sends the comparison below, without evidence or bodies, to your AI provider">
            {drafting ? 'Drafting…' : 'Draft retest letter'}
          </Button>
        </div>
        {#if letterError}<p class="error" role="alert">Retest letter: {letterError}</p>{/if}
        {#if letter}
          <div role="status">
            <span class="tag">AI suggestion</span>
            <span>Exported to <span class="mono">{sanitizeText(letter.path)}</span></span>
            <pre>{letter.markdown}</pre>
          </div>
        {/if}
      </div>
      {#each BUCKETS as bucket (bucket.id)}
        <h3>{bucket.label} ({diff[bucket.id].length})</h3>
        {#if diff[bucket.id].length}
          <ul>
            {#each diff[bucket.id] as e, i (i)}
              <li>
                <span class="sev">
                  {bucket.id === 'severity_changed'
                    ? `${sanitizeText(e.old_severity)} → ${sanitizeText(e.new_severity)}`
                    : sanitizeText(e.severity) || 'unknown'}
                </span>
                <span class="name">{sanitizeText(e.name || e.template)}</span>
                <span class="mono">{sanitizeText(e.template)}</span>
                <span class="mono">{sanitizeText(e.url || e.host)}</span>
                {#if e.first_seen}<span class="seen">first seen {sanitizeText(e.first_seen)}</span>{/if}
              </li>
            {/each}
          </ul>
        {/if}
      {/each}
    {/if}
  </div>
</section>

<style>
  .diff { flex: 1; min-height: 0; display: flex; flex-direction: column; border-top: 1px solid var(--line-1); }
  .close { align-self: center; display: inline-flex; }
  .body { flex: 1; min-height: 0; overflow-y: auto; padding: var(--s2) var(--s3); user-select: text; }
  h3 { margin: var(--s2) 0 var(--s1); color: var(--tx-hi); font: var(--w-label) var(--fs-label)/var(--lh-label) var(--font-label); letter-spacing: var(--tr-label); text-transform: uppercase; }
  ul { margin: 0; padding: 0; list-style: none; }
  li { display: flex; flex-wrap: wrap; gap: var(--s3); padding: var(--s1) 0; border-bottom: 1px solid var(--line-1); color: var(--tx); }
  .sev, .seen { color: var(--tx-mid); }
  .mono { font: var(--w-body) var(--fs-mono)/var(--lh-mono) var(--font-mono); color: var(--tx-mid); overflow-wrap: anywhere; }
  .consent { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s2); }
  .which { color: var(--tx-mid); }
  .actions { display: flex; padding: var(--s2) 0; }
  .tag { margin-right: var(--s2); color: var(--tx-hi); font: var(--w-label) var(--fs-micro)/var(--lh-micro) var(--font-label); letter-spacing: var(--tr-micro); text-transform: uppercase; }
  pre { margin: var(--s2) 0; white-space: pre-wrap; overflow-wrap: anywhere; padding: var(--s2); border: 1px solid var(--line-1); color: var(--tx); font: var(--w-body) var(--fs-mono)/var(--lh-mono) var(--font-mono); }
  .note { margin: 0; color: var(--tx-mid); }
  .error { margin: 0; color: var(--st-failed); }
</style>
