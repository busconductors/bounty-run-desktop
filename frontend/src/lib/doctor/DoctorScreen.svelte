<script>
  // The toolchain report with a re-check. api: { report, recheck, install, installAllCore }.
  import Button from '../ui/Button.svelte';
  import DoctorTable from './DoctorTable.svelte';

  let { api } = $props();

  let report = $state(null);
  let error = $state('');
  let busy = $state(true);
  let seq = 0; // only the latest request may land

  const messageOf = (e) => e?.cause?.message ?? e?.message ?? String(e);

  async function run(fn) {
    const mine = ++seq;
    busy = true;
    try {
      const next = await fn();
      if (mine !== seq) return;
      report = next;
      error = '';
    } catch (e) {
      if (mine !== seq) return;
      error = messageOf(e);
    } finally {
      if (mine === seq) busy = false;
    }
  }

  // Install actions run the engine's setup. A failed install surfaces its
  // message, then the report is re-read so partial progress still shows.
  let installError = $state('');
  async function install(fn) {
    installError = '';
    await run(async () => {
      try {
        return await fn();
      } catch (e) {
        installError = messageOf(e);
        return api.recheck();
      }
    });
  }

  const hasCoreGap = $derived(
    // A bulk install covers plain rows, and installs Go for those that need it.
    (report?.rows ?? []).some((r) => !r.optional && (!r.action || r.action === 'install_go') && (r.status === 'missing' || r.status === 'error')),
  );

  // Only Windows reports these.
  const unavailable = $derived((report?.rows ?? []).filter((r) => r.status === 'unavailable').length);

  run(() => api.report());
</script>

<div class="screen">
  <header class="bar">
    <span class="summary">
      {#if report && report.missing > 0}{report.missing} {report.missing === 1 ? 'tool' : 'tools'} missing
      {:else if report}{unavailable ? 'All available tools present' : 'All tools present'}
      {:else if busy}Checking tools…{/if}
    </span>
    <span class="actions">
      {#if api.installAllCore && hasCoreGap}
        <Button disabled={busy} onclick={() => install(() => api.installAllCore())}>Install all core</Button>
      {/if}
      <Button variant="primary" disabled={busy} onclick={() => run(() => api.recheck())}>Re-check</Button>
    </span>
  </header>
  {#if unavailable}
    <p class="note" role="note">
      {unavailable} {unavailable === 1 ? 'tool is' : 'tools are'} not available on Windows. This is expected: scans run, and the stages that use {unavailable === 1 ? 'it' : 'them'} are limited.
    </p>
  {/if}
  {#if installError}<p class="error" role="alert">Install failed: {installError}</p>{/if}
  {#if error}<p class="error" role="alert">Tool check failed: {error}</p>{/if}
  {#if report}<DoctorTable rows={report.rows ?? []} {busy} oninstall={api.install ? (name) => install(() => api.install(name)) : undefined} />{/if}
</div>

<style>
  .screen { padding: var(--s4); }
  .bar { display: flex; align-items: center; justify-content: space-between; margin-bottom: var(--s4); color: var(--tx-mid); }
  .actions { display: inline-flex; gap: var(--s3); }
  .note { margin-bottom: var(--s4); color: var(--tx-mid); }
  /* Install errors carry the installer's output, one line each. */
  .error { color: var(--st-failed); white-space: pre-wrap; overflow-wrap: anywhere; }
</style>
