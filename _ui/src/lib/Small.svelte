<script lang="ts">
  import type { Snippet } from 'svelte';
  import Logo from '@/lib/Logo.svelte';
  import { session } from '@/lib/state.svelte';

  let { title, text, children }: { title: string; text?: string; children?: Snippet } = $props();
</script>

<svelte:head><title>{title} · {session.info?.name ?? 'kod.cafe'}</title></svelte:head>

<main class="mx-auto w-full max-w-[25rem] px-5 pt-[9vh] pb-16">
  <a href="/" class="mb-8 inline-flex items-center gap-2 font-semibold"><Logo />{session.info?.name ?? 'kod.cafe'}</a>
  <h1 class="text-2xl">{title}</h1>
  {#if text}<p class="mt-2 text-muted">{text}</p>{/if}
  <div class="mt-6 space-y-4">{@render children?.()}</div>
</main>
