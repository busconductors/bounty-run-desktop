<script>
  import ToolsPanel from '../../src/lib/settings/ToolsPanel.svelte';
  let { initial, errors = {}, settingsApiProp, launchApiProp, onopendoctor } = $props();
  // svelte-ignore state_referenced_locally
  let draft = $state(initial);
</script>

<ToolsPanel bind:draft {errors} {onopendoctor} {settingsApiProp} {launchApiProp} />
<pre data-testid="draft">{JSON.stringify($state.snapshot(draft))}</pre>
