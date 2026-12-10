<script>
  // The Monitor view bound to the real backend: the runs API, the event bus
  // and the engine stage catalog. It drives the status bar while shown.
  import { onDestroy } from 'svelte';
  import { aiApi, launchApi, runsApi } from '../lib/bridge/api.js';
  import ConsentBar from '../lib/ai/ConsentBar.svelte';
  import { onEvent } from '../lib/bridge/window.js';
  import MonitorScreen from '../lib/monitor/MonitorScreen.svelte';
  import { setRunStatus } from '../lib/shell/status.svelte.js';

  let { run = null, onselect } = $props();

  onDestroy(() => setRunStatus(null));
</script>

<section class="view" data-view="monitor">
  <ConsentBar dir={run?.dir ?? ''} api={aiApi} />
  <div class="screen">
    <MonitorScreen {run} api={runsApi} stages={launchApi.stages} on={onEvent} {onselect} onstatus={setRunStatus} />
  </div>
</section>

<style>
  .view { height: 100%; display: flex; flex-direction: column; overflow: hidden; background: var(--bg-1); }
  .screen { flex: 1; min-height: 0; }
</style>
