<script>
  import AIPanel from '../../src/lib/settings/AIPanel.svelte';
  let { initial, errors = {}, aiApi } = $props();
  // svelte-ignore state_referenced_locally
  let draft = $state(initial);
</script>

<AIPanel bind:draft {errors} {aiApi} />
<pre data-testid="draft">{JSON.stringify($state.snapshot(draft))}</pre>
