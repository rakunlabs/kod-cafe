<script lang="ts">
  import { onMount } from 'svelte';
  import { said, web } from '@/lib/api';
  import Field from '@/lib/Field.svelte';
  import Notice from '@/lib/Notice.svelte';

  let { onsaved }: { onsaved: () => unknown } = $props();

  type Admin = { url: string; key: string; known: boolean };
  let addresses = $state('');
  let admin = $state<Admin[]>([]);
  let own = $state('');
  let ready = $state(false);
  let error = $state('');
  let notice = $state('');
  let busy = $state(false);

  async function read() {
    const now = await web<{ addresses: string[]; admin: string[]; own: string }>('GET', '/admin/relays');
    own = now.own;
    addresses = now.addresses.join('\n');
    admin = now.admin.map((url) => ({ url, key: '', known: true }));
    ready = true;
  }
  onMount(() => read().catch((e) => (error = said(e))));

  async function save(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = notice = '';
    try {
      await web('PUT', '/admin/relays', { addresses: addresses.split(/\s+/).filter(Boolean), admin: admin.map(({ url, key }) => ({ url, key })) });
      await read();
      notice = 'Saved.';
      onsaved();
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }
</script>

<section class="mt-12 max-w-md" aria-labelledby="relays">
  <h2 id="relays" class="text-lg">Relays</h2>
  <p class="mt-1 text-muted">The <code class="font-mono text-sm">kod-server</code>s that the rooms go through.</p>
  {#if ready}
    <form class="mt-4 space-y-4" onsubmit={save}>
      <div>
        <label class="mb-1 block text-sm font-medium" for="addresses">Addresses for kod</label>
        <textarea id="addresses" class="input font-mono text-sm" rows="2" spellcheck="false" bind:value={addresses} aria-describedby="addresses-hint"></textarea>
        <p id="addresses-hint" class="mt-1 text-[13px] leading-5 text-muted">One in each line. Only these get tickets. Empty for {own}.</p>
      </div>
      {#each admin as one, i (i)}
        <fieldset class="space-y-3 rounded-md border border-line p-4">
          <legend class="px-1 text-sm font-medium">Seen on this page</legend>
          <Field label="Address from this server" type="url" bind:value={one.url} required autocomplete="off" hint="Such as http://127.0.0.1:4455" />
          <Field label="Admin key" type="password" bind:value={one.key} required={!one.known} autocomplete="new-password" hint={one.known ? 'Empty to keep the one that is saved.' : 'What is in the file for kod-server --admin-key-file.'} />
          <button type="button" class="btn btn-small" onclick={() => (admin = admin.filter((_, other) => other !== i))}>Take away</button>
        </fieldset>
      {/each}
      {#if error}<Notice>{error}</Notice>{/if}
      {#if notice}<Notice kind="ok">{notice}</Notice>{/if}
      <div class="flex flex-wrap gap-2">
        <button class="btn btn-main" disabled={busy}>Save</button>
        <button type="button" class="btn" onclick={() => (admin = [...admin, { url: '', key: '', known: false }])}>Add one to see its rooms</button>
      </div>
    </form>
  {:else if error}<div class="mt-4"><Notice>{error}</Notice></div>{/if}
</section>
