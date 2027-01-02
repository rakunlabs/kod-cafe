<script lang="ts">
  let { label, short, question, disabled = false, onyes }: { label: string; short?: string; question: string; disabled?: boolean; onyes: () => unknown } = $props();
  let asking = $state(false);
</script>

{#if asking}
  <div class="flex flex-wrap items-center gap-2" role="group" aria-label={label}>
    <span class="mr-1 text-sm">{question}</span>
    <button class="btn btn-small btn-danger" {disabled} onclick={() => { asking = false; onyes(); }}>{label}</button>
    <!-- svelte-ignore a11y_autofocus -->
    <button class="btn btn-small btn-quiet" autofocus onclick={() => (asking = false)}>Cancel</button>
  </div>
{:else}
  <button class="btn btn-small btn-danger" {disabled} aria-label={label} onclick={() => (asking = true)}>{short ?? label}</button>
{/if}
