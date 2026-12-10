<script>
  let { draft = $bindable(), errors = {} } = $props();
</script>

<label>Proxy <input bind:value={draft.launch.Proxy} /></label>
<span data-testid="proxy-error">{errors['launch.Proxy'] ?? ''}</span>
