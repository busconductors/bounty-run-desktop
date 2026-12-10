<script>
  import LaunchDefaultsPanel from '../../src/lib/settings/LaunchDefaultsPanel.svelte';
  let { initial, errors = {} } = $props();
  // svelte-ignore state_referenced_locally
  let draft = $state(initial);
</script>

<LaunchDefaultsPanel bind:draft {errors} />
<pre data-testid="draft">{JSON.stringify($state.snapshot(draft))}</pre>
