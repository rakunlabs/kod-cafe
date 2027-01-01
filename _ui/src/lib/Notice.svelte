<script lang="ts">
  import type { Snippet } from 'svelte';

  let { kind = 'danger', children }: { kind?: 'danger' | 'ok' | 'warn'; children: Snippet } = $props();
  const look = { danger: 'bg-danger-soft text-danger', ok: 'bg-ok-soft text-ok', warn: 'bg-warn-soft text-warn' };
</script>

<div role={kind === 'ok' ? 'status' : 'alert'} class="rounded-md px-3.5 py-2.5 text-sm break-words {look[kind]}">{@render children()}</div>
