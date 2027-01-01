<script lang="ts">
  import { onMount } from 'svelte';
  import { said, web, type OpenRoom } from '@/lib/api';
  import Confirm from '@/lib/Confirm.svelte';
  import { ago, many, size } from '@/lib/format';
  import Notice from '@/lib/Notice.svelte';
  import Page from '@/lib/Page.svelte';

  type Relay = { url: string; version: string; rooms: OpenRoom[]; error?: string };
  let relays = $state<Relay[] | null>(null);
  let error = $state('');
  let busy = $state(false);

  async function load() {
    try {
      relays = (await web<{ relays: Relay[] }>('GET', '/admin/rooms')).relays;
      relays.forEach((relay) => relay.rooms.sort((a, b) => b.bytes - a.bytes));
    } catch (e) {
      error = said(e);
    }
  }
  onMount(() => {
    load();
    const timer = setInterval(() => document.hidden || load(), 10_000);
    return () => clearInterval(timer);
  });

  async function end(what: 'close' | 'remove', relay: string, room: string, account = '') {
    busy = true;
    error = '';
    try {
      await web('POST', '/admin/rooms/' + what, { relay, room, account });
      await load();
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }
</script>

<Page title="Open rooms" text="You can't see what is in a room, or what the project is called. Closing a room and removing somebody hold for an hour. To keep somebody out for good, disable the account.">
  {#if error}<div class="mb-5"><Notice>{error}</Notice></div>{/if}
  {#if !relays}
    {#if !error}<div class="h-40 animate-pulse rounded-lg bg-layer" role="status"><span class="sr-only">Loading</span></div>{/if}
  {:else}
    {#each relays as relay (relay.url)}
      <section class="mb-10">
        <h2 class="text-[15px] break-all">{relay.url}</h2>
        {#if relay.error}
          <div class="mt-3"><Notice>{relay.error}</Notice></div>
        {:else}
          <p class="text-sm text-muted">{many(relay.rooms.length, 'room')}, kod-server {relay.version}</p>
          {#if relay.rooms.length}
            <ul class="rows mt-3 border-y border-line">
              {#each relay.rooms as room (room.room)}
                <li>
                  <details>
                    <summary class="flex flex-wrap items-center gap-x-4 py-3">
                      <span class="min-w-0 flex-1 truncate font-medium">{room.owner?.name ?? 'Without an account'}</span>
                      <span class="text-sm text-muted tabular-nums">{many(room.guests.length, 'guest')}, {ago(room.since)}, {size(room.bytes)}</span>
                    </summary>
                    <div class="pb-5">
                      <p class="font-mono text-[13px] break-all text-muted">{room.room}</p>
                      <ul class="my-3 max-w-md">
                        {#each room.guests as guest, i (i)}
                          <li class="flex min-h-10 items-center justify-between gap-3">
                            <span class="min-w-0 truncate">{guest.account?.name ?? 'Without an account'} <span class="text-sm text-muted">{ago(guest.since)}</span></span>
                            {#if guest.account}<button class="btn btn-small" disabled={busy} aria-label="Remove {guest.account.name}" onclick={() => end('remove', relay.url, room.room, guest.account!.id)}>Remove</button>{/if}
                          </li>
                        {/each}
                      </ul>
                      <Confirm label="Close room" question="Everybody in it is disconnected." disabled={busy} onyes={() => end('close', relay.url, room.room)} />
                    </div>
                  </details>
                </li>
              {/each}
            </ul>
          {/if}
        {/if}
      </section>
    {:else}
      <p class="max-w-[60ch] text-muted">There is no relay in the settings. <code class="font-mono text-sm">relay_admin</code> needs the address of a <code class="font-mono text-sm">kod-server</code> and its admin key.</p>
    {/each}
  {/if}
</Page>
