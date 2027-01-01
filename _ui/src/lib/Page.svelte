<script lang="ts">
  import type { Snippet } from 'svelte';
  import { session } from '@/lib/state.svelte';

  let { title, text, actions, children }: { title: string; text?: string; actions?: Snippet; children: Snippet } = $props();
</script>

<svelte:head><title>{title} · {session.info?.name ?? 'kod.cafe'}</title></svelte:head>

<main class="mx-auto w-full max-w-3xl px-5 pt-10 pb-20">
  <div class="flex flex-wrap items-start justify-between gap-4">
    <div class="max-w-[60ch]">
      <h1 class="text-2xl">{title}</h1>
      {#if text}<p class="mt-2 text-muted">{text}</p>{/if}
    </div>
    {@render actions?.()}
  </div>
  <div class="mt-8">{@render children()}</div>
</main>
