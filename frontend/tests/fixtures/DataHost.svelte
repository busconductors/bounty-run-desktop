<script>
  import DataPanel from '../../src/lib/settings/DataPanel.svelte';
  let { initial, errors = {}, settingsApiProp } = $props();
  // svelte-ignore state_referenced_locally
  let draft = $state(initial);
</script>

<DataPanel bind:draft {errors} {settingsApiProp} />
<pre data-testid="draft">{JSON.stringify($state.snapshot(draft))}</pre>
