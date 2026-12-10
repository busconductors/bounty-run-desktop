<script>
  // Persisted launch defaults and app preferences. api: { get, save, reset }.
  // Extension point: the `panels` prop maps a section id (launch, appearance,
  // tools, data, ai) to a component rendered with { draft (bindable), errors,
  // onopendoctor }; later steps fill DEFAULT_PANELS below. errors maps
  // JSON paths such as "launch.Proxy" to messages.
  import { onDestroy, onMount } from 'svelte';
  import { clearPreviewTheme, setPreviewTheme } from '../theme.svelte.js';
  import Button from '../ui/Button.svelte';
  import { settingsApi } from '../bridge/api.js';
  import LaunchDefaultsPanel from './LaunchDefaultsPanel.svelte';
  import AppearancePanel from './AppearancePanel.svelte';
  import ToolsPanel from './ToolsPanel.svelte';
  import DataPanel from './DataPanel.svelte';
  import AIPanel from './AIPanel.svelte';
  import { applySavedDataFlag } from '../launch/session.svelte.js';
  import { applySaved, loadSettings, settings } from './store.svelte.js';

  let { api = settingsApi, onopendoctor = undefined, panels = {} } = $props();

  // Section id -> panel component (LaunchDefaultsPanel, AppearancePanel,
  // ToolsPanel, DataPanel as they land).
  const DEFAULT_PANELS = { launch: LaunchDefaultsPanel, appearance: AppearancePanel, tools: ToolsPanel, data: DataPanel, ai: AIPanel };
  const panelFor = (id) => panels[id] ?? DEFAULT_PANELS[id] ?? null;

  const SECTIONS = [
    { id: 'launch', label: 'Launch defaults', blurb: 'Defaults for the Launch form.' },
    { id: 'appearance', label: 'Appearance', blurb: 'Density, app theme and report theme.' },
    { id: 'tools', label: 'Tools & engine', blurb: 'Engine and tool locations.' },
    { id: 'data', label: 'Data', blurb: 'Where run data lives.' },
    { id: 'ai', label: 'AI', blurb: 'Language-model provider and key.' },
  ];

  const messageOf = (e) => e?.cause?.message ?? e?.message ?? String(e);
  const clone = (v) => (v == null ? null : JSON.parse(JSON.stringify(v)));
  const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

  let draft = $state(null);
  let errors = $state({});
  let status = $state('');
  let failure = $state('');
  let busy = $state(false);
  let confirmReset = $state(false);
  let current = $state('launch');

  const dirty = $derived(draft != null && !same($state.snapshot(draft), $state.snapshot(settings.value)));

  // Seed the draft once the load settles.
  onMount(() => {
    loadSettings(api).then(() => {
      if (draft === null) draft = clone($state.snapshot(settings.value));
    });
  });

  // Show the draft's app theme live while it differs from the saved one. Once
  // Save, Discard or Restore defaults makes them equal the preview clears and
  // the saved value takes over; a failed Save leaves the draft, so the preview
  // stays. Leaving the screen drops any unsaved preview.
  $effect(() => {
    const theme = draft?.app?.theme;
    if (theme != null && theme !== settings.value?.app?.theme) setPreviewTheme(theme);
    else clearPreviewTheme();
  });
  onDestroy(clearPreviewTheme);

  function discard() {
    draft = clone($state.snapshot(settings.value));
    errors = {};
    failure = '';
    status = '';
    confirmReset = false;
  }

  async function save() {
    busy = true;
    status = '';
    failure = '';
    errors = {};
    try {
      const saved = await api.save($state.snapshot(draft));
      applySaved(saved);
      // One-shot refresh saved on mid-session: pre-check the Launch form too.
      applySavedDataFlag(saved);
      draft = clone(saved);
      status = 'Saved';
    } catch (e) {
      const cause = e?.cause;
      failure = messageOf(e);
      if (cause?.kind === 'validation' && cause.fields) errors = { ...cause.fields };
    } finally {
      busy = false;
    }
  }

  async function restore() {
    if (!confirmReset) {
      confirmReset = true;
      return;
    }
    confirmReset = false;
    busy = true;
    status = '';
    failure = '';
    errors = {};
    try {
      const restored = await api.reset();
      applySaved(restored);
      draft = clone(restored);
      status = 'Defaults restored';
    } catch (e) {
      failure = messageOf(e);
    } finally {
      busy = false;
    }
  }
</script>

<div class="screen">
  <header class="bar">
    <span class="note">Settings pre-fill the next Launch form. Running scans are never changed.</span>
    <span class="actions">
      {#if status}<span class="status" role="status">{status}</span>{/if}
      <Button variant="ghost" disabled={busy || !dirty} onclick={discard}>Discard changes</Button>
      <Button variant="danger" disabled={busy || draft == null} onclick={restore}>
        {confirmReset ? 'Click again to confirm' : 'Restore defaults'}
      </Button>
      <Button variant="primary" disabled={busy || !dirty} onclick={save}>Save</Button>
    </span>
  </header>
  {#if settings.error}
    <p class="error" role="alert">Could not load settings: {settings.error}. Built-in defaults are in effect.</p>
  {/if}
  {#if failure}<p class="error" role="alert">{failure}</p>{/if}

  <div class="body">
    <nav class="nav" aria-label="Settings sections">
      {#each SECTIONS as s (s.id)}
        <button type="button" class="item" class:on={current === s.id} aria-current={current === s.id ? 'true' : undefined} onclick={() => (current = s.id)}>
          {s.label}
        </button>
      {/each}
    </nav>
    <div class="content">
      {#each SECTIONS as s (s.id)}
        {#if current === s.id}
          <section class="section" aria-labelledby={`settings-${s.id}`} data-section={s.id}>
            <h2 id={`settings-${s.id}`}>{s.label}</h2>
            {#if draft == null}
              <p class="hint">{settings.loaded ? 'Settings are unavailable.' : 'Loading…'}</p>
            {:else if panelFor(s.id)}
              {@const Panel = panelFor(s.id)}
              <Panel bind:draft {errors} {onopendoctor} />
            {:else}
              <p class="hint">{s.blurb}</p>
            {/if}
          </section>
        {/if}
      {/each}
    </div>
  </div>
</div>

<style>
  .screen { display: flex; flex-direction: column; min-height: 100%; padding: var(--s4); gap: var(--s3); }
  .bar { display: flex; align-items: center; justify-content: space-between; gap: var(--s4); color: var(--tx-mid); }
  .actions { display: inline-flex; align-items: center; gap: var(--s3); }
  .status { color: var(--st-ok); }
  .error { margin: 0; color: var(--st-failed); }
  .body { display: flex; gap: var(--s6); min-height: 0; }
  .nav { display: flex; flex-direction: column; gap: var(--s1); flex: none; width: var(--form-label-w); }
  .item {
    text-align: left;
    padding: var(--s2) var(--s3);
    background: none;
    border: 0;
    border-left: 2px solid transparent;
    color: var(--tx-mid);
    font: var(--w-value) var(--fs-label)/var(--lh-label) var(--font-label);
    letter-spacing: var(--tr-label);
    text-transform: uppercase;
    cursor: pointer;
  }
  .item:hover { color: var(--tx-hi); background: var(--bg-3); }
  .item:focus-visible { outline: 1px solid var(--red-400); outline-offset: 2px; }
  .item.on { color: var(--tx-hi); border-left-color: var(--red-500); background: var(--bg-2); }
  .content { flex: 1; min-width: 0; }
  h2 { margin: 0 0 var(--s3); color: var(--tx-hi); font: var(--w-label) var(--fs-section)/var(--lh-section) var(--font-label); }
  .hint { margin: 0; color: var(--tx-mid); }
</style>
