<script>
  // One run's findings, read from the run directory (not replayed from
  // events), in the Monitor's findings table. api: { get(dir) } returning
  // { findings, indexAvailable, pending, missing }. A partly written
  // findings.json comes back pending and is asked for again; it is never an
  // error. Everything shown is engine text, rendered as text.
  import FindingsTable from '../monitor/FindingsTable.svelte';
  import { sevKey } from '../monitor/store.svelte.js';
  import { sanitizeText } from '../monitor/text.js';
  import { prefs } from '../settings/store.svelte.js';
  import Button from '../ui/Button.svelte';
  import Checkbox from '../ui/Checkbox.svelte';
  import SubmissionDrawer from './SubmissionDrawer.svelte';

  // submissions: SubmissionDrawer's api; without it no draft is offered.
  // triage: { run(dir), accept(dir, fp) }; without it no triage is offered.
  let { dir = '', api, report = undefined, submissions = undefined, triage = undefined, retryMs = 1000, maxRetries = 30 } = $props();

  let result = $state.raw(null);
  let error = $state('');
  let loading = $state(false);
  let selected = $state(0);
  // Starts from the saved default; the toggle is a session override.
  let density = $state(prefs().density);
  let gaveUp = $state(false);
  let attempt = $state(0);
  // The finding whose draft is open, and the model choice per selected row.
  let drafting = $state.raw(null);
  let useCritical = $state(false);
  // Below this the AI thinks a finding is probably not real.
  const LIKELY_FP = 0.3;
  let assessed = $state.raw(null);
  let triaging = $state(false);
  let triageError = $state('');
  let accepted = $state.raw([]);

  $effect(() => {
    const target = dir;
    attempt; // Retry re-runs this effect
    result = null;
    gaveUp = false;
    error = '';
    selected = 0;
    drafting = null;
    assessed = null;
    triaging = false;
    triageError = '';
    accepted = [];
    if (!target) return;
    let live = true;
    let timer = 0;
    let tries = 0;
    loading = true;
    const load = async () => {
      try {
        const next = await api.get(target);
        if (!live) return;
        result = next;
        error = '';
        if (next?.pending && tries++ < maxRetries) timer = setTimeout(load, retryMs);
        else {
          gaveUp = !!next?.pending;
          loading = false;
        }
      } catch (e) {
        if (!live) return;
        error = sanitizeText(e?.cause?.message ?? e?.message ?? e);
        loading = false;
      }
    };
    load();
    return () => {
      live = false;
      clearTimeout(timer);
    };
  });

  const messageOf = (e) => sanitizeText(e?.cause?.message ?? e?.message ?? e);

  async function runTriage() {
    const target = dir;
    triaging = true;
    triageError = '';
    try {
      const next = await triage.run(target);
      if (target === dir) assessed = next;
    } catch (e) {
      if (target === dir) triageError = messageOf(e);
    } finally {
      if (target === dir) triaging = false;
    }
  }

  async function accept(fp) {
    const target = dir;
    triageError = '';
    try {
      await triage.accept(target, fp);
      if (target === dir) accepted = [...accepted, fp];
    } catch (e) {
      if (target === dir) triageError = messageOf(e);
    }
  }

  const aiFields = (entry) =>
    entry ? { priority: entry.priority, likelyFp: entry.likelyTruePositive != null && entry.likelyTruePositive < LIKELY_FP } : {};

  const rows = $derived(
    (result?.findings ?? []).map((f, i) => ({
      ...aiFields(assessed?.entries?.[f.fingerprint]),
      seq: i + 1,
      sev: sevKey(f.severity),
      severity: sanitizeText(f.severity),
      template: sanitizeText(f.template),
      host: sanitizeText(f.host),
      url: sanitizeText(f.url),
      summary: sanitizeText(f.name),
      t: 0,
      fingerprint: f.fingerprint ?? '',
      evidencePath: f.evidencePath ?? '',
    })),
  );
  const counts = $derived.by(() => {
    const c = { critical: 0, high: 0, medium: 0, low: 0, info: 0, other: 0 };
    for (const f of rows) c[f.sev]++;
    return c;
  });
  const current = $derived(rows.find((f) => f.seq === selected) ?? null);
  const severe = $derived(current?.sev === 'critical' || current?.sev === 'high');
  function select(seq) {
    if (seq !== selected) {
      useCritical = false;
      drafting = null;
    }
    selected = seq;
  }
  const advice = $derived(current?.fingerprint ? (assessed?.entries?.[current.fingerprint] ?? null) : null);
  const stamp = $derived(dir ? dir.split(/[\\/]/).filter(Boolean).slice(-2).join(' / ') : '');
</script>

<section class="screen" data-view="findings">
  {#if !dir}
    <p class="note">Pick a run in Runs to see its findings.</p>
  {:else}
    <header class="bar">
      <span class="stamp mono">{stamp}</span>
      {#if result?.pending && gaveUp}
        <span class="error" role="alert">findings.json is incomplete or unreadable</span>
        <Button onclick={() => (attempt += 1)}>Retry</Button>
      {:else if result?.pending}<span class="note" role="status">Findings are still being written…</span>{/if}
      {#if result?.missing}<span class="note" role="status">This run wrote no findings file.</span>{/if}
      {#if result && !result.pending && !result.missing && !result.indexAvailable}
        <span class="note" role="status">Evidence link unavailable: this run has no findings index.</span>
      {/if}
      {#if error}<span class="error" role="alert">Could not read findings: {error}</span>{/if}
      {#if triage && rows.some((f) => f.fingerprint)}
        <Button disabled={triaging} onclick={runTriage}>{triaging ? 'Triaging…' : 'AI triage'}</Button>
      {/if}
      {#if assessed?.note}<span class="note" role="status">{sanitizeText(assessed.note)}</span>{/if}
      {#if assessed?.skipped}<span class="note" role="status">{assessed.skipped} without a fingerprint not triaged.</span>{/if}
      {#if triageError}<span class="error" role="alert">{triageError}</span>{/if}
    </header>
    <div class="body">
      <div class="table"><FindingsTable findings={rows} {counts} {selected} onselect={select} bind:density /></div>
      {#if current}
        <dl class="detail" aria-label="Selected finding">
          <dt>Finding</dt><dd class="mono">{current.template}</dd>
          <dt>Evidence</dt>
          <dd class="mono">{current.evidencePath || (current.fingerprint ? 'no evidence recorded' : 'evidence link unavailable')}</dd>
          {#if submissions && current.evidencePath && current.fingerprint}
            <dt>Report</dt>
            <dd class="actions">
              <Button onclick={() => (drafting = { dir, fp: current.fingerprint, useCritical: severe && useCritical })}>Draft submission</Button>
              {#if severe}
                <span class="choice"><Checkbox label="Use critical model" bind:checked={useCritical} /> Use critical model</span>
              {/if}
            </dd>
          {/if}
          {#if advice}
            <dt><span class="suggestion">AI suggestion</span></dt>
            <dd class="advice">
              <p>Priority {advice.priority}/100, {sanitizeText(advice.bountyClass)}. Suggested status: {sanitizeText(advice.suggestedStatus)}.</p>
              <p>{sanitizeText(advice.rationale)}</p>
              <ul>{#each advice.nextSteps ?? [] as step, i (i)}<li>{sanitizeText(step)}</li>{/each}</ul>
              {#if advice.likelyTruePositive != null}
                <p>Likely true positive: {Math.round(advice.likelyTruePositive * 100)}%{advice.fpReason ? ` (${sanitizeText(advice.fpReason)})` : ''}</p>
              {:else}
                <p class="muted">{assessed.fpScored ? 'No stored evidence to score.' : 'FP scoring needs evidence consent.'}</p>
              {/if}
              <div class="actions">
                <Button disabled={accepted.includes(current.fingerprint)} onclick={() => accept(current.fingerprint)}>Accept into tracker notes</Button>
                {#if accepted.includes(current.fingerprint)}<span role="status">Added to the tracker notes.</span>{/if}
              </div>
            </dd>
          {/if}
        </dl>
      {/if}
      <!-- The report viewer renders here (Task 17). -->
      {#if report}{@render report()}{/if}
      {#if drafting}
        {#key drafting}
          <SubmissionDrawer {...drafting} api={submissions} onclose={() => (drafting = null)} />
        {/key}
      {/if}
    </div>
  {/if}
</section>

<style>
  .screen { height: 100%; display: flex; flex-direction: column; min-height: 0; }
  .bar { flex: none; display: flex; align-items: center; gap: var(--s4); height: var(--panel-h); padding: 0 var(--s3); border-bottom: 1px solid var(--line-1); }
  .stamp { color: var(--tx-hi); }
  .mono { font: var(--w-body) var(--fs-mono)/var(--lh-mono) var(--font-mono); }
  .note { margin: 0; padding: var(--s3); color: var(--tx-mid); }
  .bar .note { padding: 0; }
  .error { color: var(--st-failed); }
  .body { position: relative; flex: 1; min-height: 0; display: flex; flex-direction: column; }
  .actions { display: flex; flex-wrap: wrap; align-items: center; gap: var(--s3); }
  .choice { display: inline-flex; align-items: center; gap: var(--s1); }
  .advice p, .advice ul { margin: 0 0 var(--s1); }
  .muted { color: var(--tx-mid); }
  .suggestion { padding: 0 var(--s1); border: 1px solid var(--sev-medium); border-radius: var(--radius-ctl); color: var(--tx); }
  .table { flex: 1; min-height: 0; }
  .detail { flex: none; max-height: 50%; overflow-y: auto; display: grid; grid-template-columns: var(--col-meta-key) minmax(0, 1fr); gap: var(--s1) var(--s2); margin: 0; padding: var(--s2) var(--s3); border-top: 1px solid var(--line-1); background: var(--bg-2); }
  dt { color: var(--tx-lo); }
  dd { margin: 0; color: var(--tx); overflow-wrap: anywhere; user-select: text; }
</style>
