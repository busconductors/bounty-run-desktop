<script>
  // The Launch view: the form bound to the real backend. Form values live in
  // a module-level object so they survive switching views for this session
  // (and nowhere else: never storage, never disk).
  import { launchApi } from '../lib/bridge/api.js';
  import LaunchForm from '../lib/launch/LaunchForm.svelte';
  import { consumeRefreshFlag, seedSessionForm, sessionForm } from '../lib/launch/session.svelte.js';
  import { loadSettings, settings } from '../lib/settings/store.svelte.js';

  let { onlaunched, onopendoctor } = $props();


  // Saved launch defaults seed the session form once, before the form first
  // renders (a failed load just leaves the built-in defaults).
  let seededNow = $state(false);
  const ready = $derived(settings.loaded && seededNow);
  // Seed (once per app session) as soon as settings are loaded, before the
  // form renders; the guard in seedSessionForm makes repeats harmless.
  loadSettings().then(() => {
    seedSessionForm(settings.value?.launch, settings.value?.data);
    seededNow = true;
  });
</script>

<section class="view" data-view="launch">
  {#if ready}
    <LaunchForm api={launchApi} form={sessionForm} defaults={settings.value?.launch} {onlaunched} onstarted={(request) => consumeRefreshFlag(request)} {onopendoctor} />
  {/if}
</section>

<style>
  .view { height: 100%; overflow: auto; background: var(--bg-1); }
</style>
