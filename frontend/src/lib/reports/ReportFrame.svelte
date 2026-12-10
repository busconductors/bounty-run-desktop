<script>
  // A run's summary.html in a sandboxed iframe. The report is untrusted: it is
  // scan data. sandbox="allow-scripts" (never allow-same-origin) gives it an
  // opaque origin, so its script cannot touch this window or the Wails
  // bindings, and the server adds a CSP that blocks network access. Markdown
  // reports open in the OS default app, never in this window.
  // api: { available(dir) -> { html, markdown[], pdf },
  //        openExternal(dir, name), exportPDF(dir, theme) -> path,
  //        draftSummary(dir, tone) -> { paragraphs, top_risks, cached },
  //        fillNarratives(dir) -> { findings, templates, cached, note } }
  import Button from '../ui/Button.svelte';
  import Segmented from '../ui/Segmented.svelte';
  import { sanitizeText } from '../monitor/text.js';
  import { prefs } from '../settings/store.svelte.js';

  let { dir = '', api } = $props();

  let info = $state.raw(null);
  let error = $state('');
  // The saved default theme gets the primary button; the other theme stays one click away.
  const main = $derived(prefs().pdfTheme === 'dark' ? 'dark' : 'light');
  const other = $derived(main === 'dark' ? 'light' : 'dark');
  const cap = (t) => t[0].toUpperCase() + t.slice(1);
  let exporting = $state(''); // theme being exported, or ''

  const TONES = [
    { id: 'client-pentest', label: 'Client pentest' },
    { id: 'bounty-triage', label: 'Bounty triage' },
  ];
  let tone = $state(TONES[0].id);
  let drafting = $state(false);
  let draft = $state.raw(null); // the last draft of this run, or null
  let revision = $state(0); // bumping it reloads the frame
  let filling = $state(false);
  let filled = $state.raw(null); // the last gap-fill of this run, or null

  $effect(() => {
    const target = dir;
    info = null;
    error = '';
    exporting = '';
    drafting = false;
    draft = null;
    filling = false;
    filled = null;
    if (!target) return;
    let live = true;
    api
      .available(target)
      .then((next) => live && (info = next))
      .catch((e) => live && (error = sanitizeText(e?.cause?.message ?? e?.message ?? e)));
    return () => {
      live = false;
    };
  });

  const src = $derived.by(() => {
    const [target, stamp] = dir.split(/[\\/]/).filter(Boolean).slice(-2);
    return target && stamp ? `/reports/${encodeURIComponent(target)}/${encodeURIComponent(stamp)}/summary.html` : '';
  });

  // The backend checks consent, drafts and rebuilds the report.
  async function draftSummary() {
    if (drafting) return;
    const target = dir;
    drafting = true;
    error = '';
    try {
      const next = await api.draftSummary(target, tone);
      if (dir !== target) return;
      draft = next;
      revision += 1;
    } catch (e) {
      if (dir === target) error = sanitizeText(e?.cause?.message ?? e?.message ?? e);
    } finally {
      if (dir === target) drafting = false;
    }
  }

  // The backend checks consent, fills the gaps and rebuilds the report.
  async function fillNarratives() {
    if (filling) return;
    const target = dir;
    filling = true;
    error = '';
    try {
      const next = await api.fillNarratives(target);
      if (dir !== target) return;
      filled = next;
      revision += 1;
    } catch (e) {
      if (dir === target) error = sanitizeText(e?.cause?.message ?? e?.message ?? e);
    } finally {
      if (dir === target) filling = false;
    }
  }

  const plural = (n, word) => `${n} ${word}${n === 1 ? '' : 's'}`;

  async function openExternal(name) {
    error = '';
    try {
      await api.openExternal(dir, name);
    } catch (e) {
      error = sanitizeText(e?.cause?.message ?? e?.message ?? e);
    }
  }

  // An export outlives a dir switch, so every write is guarded by `dir === target`:
  // a stale export must never touch the current run's state.
  async function exportPDF(theme) {
    if (exporting) return;
    const target = dir;
    exporting = theme;
    error = '';
    try {
      await api.exportPDF(target, theme);
      // Record the file before opening it: if opening fails the button stays for a retry.
      if (dir === target && info) info = { ...info, pdf: true };
      await api.openExternal(target, 'report.pdf');
    } catch (e) {
      if (dir === target) error = sanitizeText(e?.cause?.message ?? e?.message ?? e);
    } finally {
      if (dir === target) exporting = '';
    }
  }
</script>

<section class="report" data-view="report" aria-label="Report">
  {#if error}<p class="error" role="alert">Report: {error}</p>{/if}
  {#if info}
    {#if info.markdown?.length || info.html || info.pdf}
      <div class="open">
        {#each info.markdown ?? [] as name (name)}
          <Button onclick={() => openExternal(name)} title="Open in the default app">Open {name}</Button>
        {/each}
        {#if info.html}
          <Button variant="primary" disabled={exporting} onclick={() => exportPDF(main)} title="Export the report to a {cap(main)} PDF and open it">
            {exporting === main ? 'Exporting PDF…' : `Export PDF (${cap(main)})`}
          </Button>
          <Button disabled={exporting} onclick={() => exportPDF(other)} title="Export the report to a {cap(other)} PDF and open it">
            {exporting === other ? 'Exporting PDF…' : `Export PDF (${cap(other)})`}
          </Button>
        {/if}
        {#if info.pdf}
          <Button disabled={exporting} onclick={() => openExternal('report.pdf')} title="Open in the default app">Open report.pdf</Button>
        {/if}
      </div>
    {/if}
    {#if info.html}
      <div class="open">
        <Segmented label="Summary tone" options={TONES} bind:value={tone} />
        <Button disabled={drafting} onclick={draftSummary} title="Sends run metadata, without request or response bodies, to your AI provider">
          {drafting ? 'Drafting…' : 'Draft executive summary'}
        </Button>
        <Button disabled={filling} onclick={fillNarratives} title="Sends template ids and their scanner descriptions, no run evidence, to your AI provider">
          {filling ? 'Filling…' : 'Fill narratives'}
        </Button>
      </div>
    {/if}
    {#if draft}
      <div class="draft" role="status">
        <span class="tag">AI suggestion</span>
        <span>Added to the report’s executive summary. Top risks:</span>
        <ol>
          {#each draft.top_risks ?? [] as risk, i (i)}
            <li>{sanitizeText(risk)}</li>
          {/each}
        </ol>
      </div>
    {/if}
    {#if filled}
      <div class="draft" role="status">
        <span class="tag">AI suggestion</span>
        <span>
          {filled.findings
            ? `Added impact and remediation text to ${plural(filled.findings, 'finding')} (${plural(filled.templates, 'template')}, ${filled.cached} from cache).`
            : 'There was nothing to fill.'}
        </span>
        {#if filled.note}<span>{sanitizeText(filled.note)}</span>{/if}
      </div>
    {/if}
    {#if info.html && src}
      {#key revision}
        <iframe title="Run report" {src} sandbox="allow-scripts" referrerpolicy="no-referrer"></iframe>
      {/key}
    {:else}
      <p class="note">No report for this run</p>
    {/if}
  {/if}
</section>

<style>
  .report { flex: none; display: flex; flex-direction: column; height: 50%; min-height: 0; border-top: 1px solid var(--line-1); }
  .open { flex: none; display: flex; gap: var(--s2); padding: var(--s2) var(--s3); }
  iframe { flex: 1; min-height: 0; width: 100%; border: 0; background: var(--bg-0); }
  .note { margin: 0; padding: var(--s3); color: var(--tx-mid); }
  .error { margin: 0; padding: var(--s2) var(--s3); color: var(--st-failed); }
  .draft { flex: none; max-height: 30%; overflow-y: auto; padding: 0 var(--s3) var(--s2); color: var(--tx-mid); user-select: text; }
  .tag { margin-right: var(--s2); color: var(--tx-hi); font: var(--w-label) var(--fs-micro)/var(--lh-micro) var(--font-label); letter-spacing: var(--tr-micro); text-transform: uppercase; }
  ol { margin: var(--s1) 0 0; padding-left: var(--s6); color: var(--tx); }
</style>
