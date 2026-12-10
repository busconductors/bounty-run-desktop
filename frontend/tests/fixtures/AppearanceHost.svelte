<script>
  import AppearancePanel from '../../src/lib/settings/AppearancePanel.svelte';
  let { initial, errors = {} } = $props();
  // svelte-ignore state_referenced_locally
  let draft = $state(initial);
</script>

<AppearancePanel bind:draft {errors} />
<pre data-testid="draft">{JSON.stringify($state.snapshot(draft))}</pre>
