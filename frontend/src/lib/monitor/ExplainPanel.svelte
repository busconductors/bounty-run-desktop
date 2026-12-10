<script>
  // "Explain" for stages that failed, were skipped or had output capped, and
  // for a finished run with no findings. explain(dir, stage) -> { cause,
  // evidence_lines[], fix_steps[], settings_hint? }; stage '' is the run.
  // The backend checks consent and sends operator data only.
  import Button from '../ui/Button.svelte';
  import { sanitizeText } from './text.js';

  let { dir = '', stages = [], run = false, explain } = $props();

  let busy = $state(null); // the stage being asked about
  let result = $state.raw(null); // { stage, ...answer }
  let error = $state('');

  $effect(() => {
    dir; // answers belong to one run
    busy = null;
    result = null;
    error = '';
  });

  async function ask(stage) {
    if (busy !== null) return;
    const target = dir;
    busy = stage;
    result = null;
    error = '';
    try {
      const next = await explain(target, stage);
      if (dir === target) result = { ...next, stage };
    } catch (e) {
      if (dir === target) error = sanitizeText(e?.cause?.message ?? e?.message ?? e);
    } finally {
      if (dir === target) busy = null;
    }
  }
</script>

{#if stages.length || run}
  <hr />
  <div class="asks">
    {#each stages as stage (stage)}
      <Button disabled={busy !== null} onclick={() => ask(stage)}>Explain {stage}</Button>
    {/each}
    {#if run}<Button disabled={busy !== null} onclick={() => ask('')}>Explain run</Button>{/if}
  </div>
  <p class="note">Uses your AI provider: operator data only (stage results, warnings, engine log, tool check).</p>
  {#if busy !== null}<p class="note" role="status">Explaining…</p>{/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if result}
    <div class="answer">
      <span class="tag">AI suggestion · {result.stage || 'run'}</span>
      <p>{sanitizeText(result.cause)}</p>
      {#if result.evidence_lines?.length}
        <ul class="mono">
          {#each result.evidence_lines as line, i (i)}<li>{sanitizeText(line)}</li>{/each}
        </ul>
      {/if}
      <ol>
        {#each result.fix_steps ?? [] as step, i (i)}<li>{sanitizeText(step)}</li>{/each}
      </ol>
      {#if result.settings_hint}<p class="note">Settings: <span class="mono">{sanitizeText(result.settings_hint)}</span></p>{/if}
    </div>
  {/if}
{/if}

<style>
  hr { width: 100%; margin: 0; border: 0; border-top: 1px solid var(--line-1); }
  .asks { display: flex; flex-wrap: wrap; gap: var(--s2); }
  .note { margin: 0; color: var(--tx-mid); }
  .error { margin: 0; color: var(--st-failed); user-select: text; }
  .answer { display: flex; flex-direction: column; gap: var(--s2); color: var(--tx); overflow-wrap: anywhere; user-select: text; }
  .answer p, ul, ol { margin: 0; }
  ul, ol { padding-left: var(--s6); }
  .tag { color: var(--tx-hi); font: var(--w-label) var(--fs-micro)/var(--lh-micro) var(--font-label); letter-spacing: var(--tr-micro); text-transform: uppercase; }
  .mono { font: var(--w-body) var(--fs-mono)/var(--lh-mono) var(--font-mono); }
</style>
