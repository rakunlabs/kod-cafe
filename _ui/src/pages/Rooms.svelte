<script lang="ts">
  import { onMount } from 'svelte';
  import { said, web, type Access, type Friends, type Person, type Room } from '@/lib/api';
  import Confirm from '@/lib/Confirm.svelte';
  import { ago, day, many, size } from '@/lib/format';
  import Notice from '@/lib/Notice.svelte';
  import Page from '@/lib/Page.svelte';

  type Inside = { people: Person[]; blocked: Person[] };
  const words: Record<Access, string> = { anyone: 'Everybody with the link', accounts: 'Everybody with an account', friends: 'Your friends', chosen: 'Only people on the list' };

  let rooms = $state<Room[] | null>(null);
  let known = $state(true);
  let error = $state('');
  let inside = $state<Record<string, Inside>>({});
  let name = $state('');
  let friends = $state<Person[]>([]);
  let busy = $state(false);

  async function load() {
    try {
      const answer = await web<{ known: boolean; rooms: Room[] }>('GET', '/rooms');
      known = answer.known;
      rooms = answer.rooms;
    } catch (e) {
      error = said(e);
    }
  }
  onMount(() => {
    load();
    web<Friends>('GET', '/friends').then((list) => (friends = list.friends), () => {});
    const timer = setInterval(() => document.hidden || load(), 15_000);
    return () => clearInterval(timer);
  });

  async function look(id: string) {
    inside[id] = await web<Inside>('GET', `/rooms/${id}`);
  }
  async function change(work: () => Promise<unknown>) {
    busy = true;
    error = '';
    try {
      await work();
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }
  const setAccess = (room: Room, access: Access) =>
    change(async () => {
      await web('PUT', `/rooms/${room.id}`, { access });
      room.access = access;
    }).finally(load);
  const rename = (room: Room, name: string) =>
    change(async () => {
      await web('PUT', `/rooms/${room.id}/name`, { name });
      await load();
    });
  const list = (id: string, method: 'PUT' | 'DELETE', which: 'people' | 'blocked', who: string) =>
    change(async () => {
      await web(method, `/rooms/${id}/${which}/${encodeURIComponent(who)}`);
      name = '';
      await look(id);
    });
</script>

{#snippet person(id: string, one: Person, which: 'people' | 'blocked')}
  <li class="flex items-center justify-between gap-3 py-1.5">
    <span class="truncate">{one.username}</span>
    <button class="btn btn-quiet btn-small" disabled={busy} aria-label="{which === 'people' ? 'Remove' : 'Unblock'} {one.username}" onclick={() => list(id, 'DELETE', which, which === 'people' ? one.username : one.id)}>{which === 'people' ? 'Remove' : 'Unblock'}</button>
  </li>
{/snippet}

<Page title="Your rooms" text="Rooms that you have opened in kod. Here you choose who may enter. What they may do in it, such as write or only read, you choose in kod.">
  {#if error}<div class="mb-5"><Notice>{error}</Notice></div>{/if}
  {#if !rooms}
    {#if !error}<div class="h-40 animate-pulse rounded-lg bg-layer" role="status"><span class="sr-only">Loading</span></div>{/if}
  {:else if !rooms.length}
    <div class="rounded-lg border border-line bg-layer px-6 py-7">
      <h2 class="text-lg">You have no rooms yet</h2>
      <p class="mt-2 max-w-[60ch] text-muted">A room is a folder on your computer that others can open in their own kod. To make one:</p>
      <ol class="mt-4 max-w-[60ch] list-decimal space-y-2 pl-5 marker:text-muted">
        <li>In the settings of kod, go to <b class="font-medium">Online</b> and turn it on.</li>
        <li>Open your folder, click the button at the right of the title bar, and choose <b class="font-medium">Create Room</b>. kod asks you to sign in here the first time.</li>
        <li>Send the invitation to the others.</li>
      </ol>
      <a class="link mt-5 inline-block text-sm" href="/#get">You don't have kod yet?</a>
    </div>
  {:else}
    <ul class="rows border-y border-line">
      {#each rooms as room (room.id)}
        <li>
          <details class="group" ontoggle={(event) => event.currentTarget.open && !inside[room.id] && change(() => look(room.id))}>
            <summary class="flex flex-wrap items-center gap-x-4 gap-y-1 py-4">
              <span class="min-w-0 flex-1">
                <span class="block truncate font-medium">{room.name || `From ${day(room.created)}`}</span>
                {#if room.name}<span class="block text-[13px] text-muted">From {day(room.created)}</span>{:else}<span class="block truncate font-mono text-[13px] text-muted">{room.id}</span>{/if}
              </span>
              <span class="text-sm text-muted">{words[room.access]}</span>
              {#if room.open}
                <span class="rounded-md bg-ok-soft px-2 py-0.5 text-[13px] font-medium text-ok">Open, {many(room.open.guests.length, 'guest')}</span>
              {:else if known}
                <span class="px-2 text-[13px] text-muted">Closed</span>
              {/if}
            </summary>
            <div class="space-y-6 pb-6">
              {#if room.open}
                <div>
                  <p class="text-sm text-muted">Open for {ago(room.open.since)}, {size(room.open.bytes)} passed on.</p>
                  {#if room.open.guests.length}<p class="mt-1 text-sm">In it now: {room.open.guests.map((guest) => guest.account?.name ?? 'somebody without an account').join(', ')}</p>{/if}
                </div>
              {/if}
              <form class="max-w-md" onsubmit={(event) => { event.preventDefault(); rename(room, new FormData(event.currentTarget).get('name') as string); }}>
                <label class="mb-1 block text-sm font-medium" for="name-{room.id}">Name</label>
                <div class="flex gap-2">
                  <input id="name-{room.id}" name="name" class="input" value={room.name} maxlength={60} autocomplete="off" placeholder="Only you see it" />
                  <button class="btn" disabled={busy}>Save</button>
                </div>
              </form>
              <div>
                <label class="mb-1 block text-sm font-medium" for="access-{room.id}">Who may enter</label>
                <select id="access-{room.id}" class="input max-w-xs" value={room.access} disabled={busy} onchange={(event) => setAccess(room, event.currentTarget.value as Access)}>
                  {#each Object.entries(words) as [access, text] (access)}<option value={access}>{text}</option>{/each}
                </select>
                <p class="mt-1 max-w-[60ch] text-[13px] text-muted">This is the same setting as in the panel of kod, and the last change counts. Everybody needs the invitation too. Who may not enter any more has to leave.{#if room.access === 'friends'} <a class="link" href="/friends">Your friends</a>{/if}</p>
              </div>
              {#if inside[room.id]}
                {@const { people, blocked } = inside[room.id]}
                {#if room.access === 'chosen' || people.length}
                  <div class="max-w-md">
                    <h3 class="text-sm font-medium">People on the list</h3>
                    <ul class="mt-1">{#each people as one (one.id)}{@render person(room.id, one, 'people')}{:else}<li class="py-1.5 text-sm text-muted">Nobody yet.</li>{/each}</ul>
                    <form class="mt-2 flex gap-2" onsubmit={(event) => { event.preventDefault(); list(room.id, 'PUT', 'people', name.trim()); }}>
                      <input class="input" aria-label="Username to add" placeholder="Username" bind:value={name} required autocapitalize="none" spellcheck="false" autocomplete="off" />
                      <button class="btn" disabled={busy}>Add</button>
                    </form>
                    {#if friends.some((one) => !people.some((own) => own.id === one.id))}
                      <div class="mt-3 flex flex-wrap items-center gap-2">
                        <span class="text-[13px] text-muted">Your friends:</span>
                        {#each friends.filter((one) => !people.some((own) => own.id === one.id)) as one (one.id)}
                          <button class="btn btn-small" disabled={busy} aria-label="Add {one.username}" onclick={() => list(room.id, 'PUT', 'people', one.username)}>{one.username}</button>
                        {/each}
                      </div>
                    {/if}
                  </div>
                {/if}
                {#if blocked.length}
                  <div class="max-w-md">
                    <h3 class="text-sm font-medium">Blocked</h3>
                    <ul class="mt-1">{#each blocked as one (one.id)}{@render person(room.id, one, 'blocked')}{/each}</ul>
                  </div>
                {/if}
              {/if}
              <Confirm label="Forget room" question="The lists of this room are gone then. Your files stay as they are." disabled={busy} onyes={() => change(async () => { await web('DELETE', `/rooms/${room.id}`); await load(); })} />
            </div>
          </details>
        </li>
      {/each}
    </ul>
    <p class="mt-4 max-w-[65ch] text-sm text-muted">kod doesn't tell this server what your project is called. A name that you enter here is only for you, and this server can read it.</p>
  {/if}
</Page>
