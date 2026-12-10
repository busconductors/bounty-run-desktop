<script>
  // What changed between two runs of one target, as the engine computes it; no
  // AI is involved. Every value is engine output, rendered as text.
  // dirs: the two run dirs in either order. api: { diff(a, b) -> { target_a,
  // new[], resolved[], persisting[], severity_changed[] } }.
  import Button from '../ui/Button.svelte';
  import { sanitizeText } from '../monitor/text.js';

  let { dirs, api, onclose } = $props();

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

  $effect(() => {
    const [a, b] = dirs;
    diff = null;
    error = '';
    let live = true;
    api.diff(a, b).then(
      (next) => live && (diff = next),
      (e) => live && (error = messageOf(e)),
    );
    return () => {
      live = false;
    };
  });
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
  .note { margin: 0; color: var(--tx-mid); }
  .error { margin: 0; color: var(--st-failed); }
</style>
