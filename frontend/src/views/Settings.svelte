<script>
  // The Settings view bound to the real backend.
  import { settingsApi } from '../lib/bridge/api.js';
  import SettingsScreen from '../lib/settings/SettingsScreen.svelte';

  let { onopendoctor = undefined } = $props();
</script>

<section class="view" data-view="settings">
  <SettingsScreen api={settingsApi} {onopendoctor} />
</section>

<style>
  .view { height: 100%; overflow: auto; background: var(--bg-1); }
</style>
