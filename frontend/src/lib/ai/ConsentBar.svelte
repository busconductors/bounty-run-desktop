<script>
  // "Allow AI on this run": the per-run consent, off by default and stored in
  // the run directory. api: { consent(dir), setConsent(dir, allow) }.
  import Toggle from '../ui/Toggle.svelte';
  import { sanitizeText } from '../monitor/text.js';

  let { dir = '', api } = $props();

  let info = $state.raw(null);
  let error = $state('');
  let busy = $state(false);

  const messageOf = (e) => sanitizeText(e?.cause?.message ?? e?.message ?? e);

  $effect(() => {
    const target = dir;
    info = null;
    error = '';
    if (!target) return;
    Promise.resolve(api.consent(target)).then(
      (next) => target === dir && (info = next),
      (e) => target === dir && (error = messageOf(e)),
    );
  });

  async function set(allow) {
    const target = dir;
    busy = true;
    error = '';
    try {
      const next = await api.setConsent(target, allow);
      if (target === dir) info = next;
    } catch (e) {
      if (target === dir) error = messageOf(e);
    } finally {
      busy = false;
    }
  }

  const scope = $derived.by(() => {
    if (!info) return '';
    if (!info.enabled) return 'Turn AI on in Settings first.';
    if (!info.allowed) return 'Nothing from this run is sent.';
    const what = info.bodiesAllowed
      ? 'Request and response bodies may be sent.'
      : info.unredacted && info.sendBodies
        ? 'Metadata only: this run kept unredacted evidence.'
        : 'Metadata only.';
    return info.notice ? `${what} ${info.notice}` : what;
  });
</script>

{#if dir}
  <div class="consent">
    <!-- The getter keeps the switch on the stored value if saving fails. -->
    <Toggle
      label="Allow AI on this run"
      bind:checked={() => info?.allowed ?? false, () => {}}
      disabled={busy || !info?.enabled}
      onchange={() => set(!info?.allowed)}
    />
    <span class="scope">{scope}</span>
    {#if error}<span class="error" role="alert">{error}</span>{/if}
  </div>
{/if}

<style>
  .consent { flex: none; display: flex; flex-wrap: wrap; align-items: center; gap: var(--s3); padding: var(--s1) var(--s3); border-bottom: 1px solid var(--line-1); }
  .scope { color: var(--tx-mid); }
  .error { color: var(--st-failed); }
</style>
