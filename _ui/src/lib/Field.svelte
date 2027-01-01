<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { HTMLInputAttributes } from 'svelte/elements';

  let {
    label,
    hint,
    value = $bindable(''),
    children,
    ...rest
  }: { label: string; hint?: string; value?: string | number; children?: Snippet } & HTMLInputAttributes = $props();
  const id = $props.id();
  let shown = $state(false);
</script>

<div>
  <label for={id} class="mb-1 block text-sm font-medium">{label}</label>
  {#if children}
    {@render children()}
  {:else}
    <div class="relative">
      <input {...rest} {id} type={shown ? 'text' : rest.type} class="input {rest.type === 'password' ? 'pr-16' : ''}" aria-describedby={hint ? id + '-hint' : undefined} bind:value />
      {#if rest.type === 'password'}
        <button type="button" class="absolute inset-y-0 right-0 px-3 text-[13px] text-muted hover:text-text" aria-pressed={shown} onclick={() => (shown = !shown)}>{shown ? 'Hide' : 'Show'}</button>
      {/if}
    </div>
  {/if}
  {#if hint}<p id={id + '-hint'} class="mt-1 text-[13px] leading-5 text-muted">{hint}</p>{/if}
</div>
