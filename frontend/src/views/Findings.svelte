<script>
  // The Findings view bound to the real backend, for the run picked in Runs.
  import { aiApi, findingsApi, reportsApi, submissionsApi, triageApi } from '../lib/bridge/api.js';
  import ConsentBar from '../lib/ai/ConsentBar.svelte';
  import FindingsScreen from '../lib/runs/FindingsScreen.svelte';
  import ReportFrame from '../lib/reports/ReportFrame.svelte';

  let { run = null } = $props();
</script>

<section class="view" data-view="findings-view">
  <ConsentBar dir={run?.dir ?? ''} api={aiApi} />
  <div class="screen">
    <FindingsScreen dir={run?.dir ?? ''} api={findingsApi} submissions={submissionsApi} triage={triageApi}>
      {#snippet report()}<ReportFrame dir={run?.dir ?? ''} api={reportsApi} />{/snippet}
    </FindingsScreen>
  </div>
</section>

<style>
  .view { height: 100%; display: flex; flex-direction: column; overflow: hidden; background: var(--bg-1); }
  .screen { flex: 1; min-height: 0; }
</style>
