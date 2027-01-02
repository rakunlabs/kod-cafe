<script lang="ts">
  import { onMount } from 'svelte';
  import { said, web } from '@/lib/api';
  import { day } from '@/lib/format';
  import Notice from '@/lib/Notice.svelte';

  type Computer = { key: string; code: string; seen: number };
  let list = $state<Computer[] | null>(null);
  let error = $state('');
  let busy = $state(false);

  const load = async () => (list = await web<Computer[]>('GET', '/devices'));
  onMount(() => load().catch((e) => (error = said(e))));

  async function forget(one: Computer) {
    busy = true;
    error = '';
    try {
      await web('DELETE', `/devices/${one.key}`);
      await load();
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }
</script>

{#if list?.length || error}
  <section aria-labelledby="computers">
    <h2 id="computers" class="text-lg">Computers with kod</h2>
    <p class="mt-1 text-muted">Invitations of your friends are encrypted for these, so this server can't read them. kod shows the same code in its room panel. Forget a computer that you don't know or don't have any more.</p>
    {#if list?.length}
      <ul class="rows mt-3 border-y border-line">
        {#each list as one (one.key)}
          <li class="flex min-h-13 items-center justify-between gap-3 py-2">
            <span class="min-w-0"><span class="block font-mono text-sm">{one.code}</span><span class="block text-[13px] text-muted">Last used {day(one.seen)}</span></span>
            <button class="btn btn-small" disabled={busy} aria-label="Forget {one.code}" onclick={() => forget(one)}>Forget</button>
          </li>
        {/each}
      </ul>
    {/if}
    {#if error}<div class="mt-3"><Notice>{error}</Notice></div>{/if}
  </section>
{/if}
