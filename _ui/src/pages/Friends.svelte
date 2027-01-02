<script lang="ts">
  import { onMount } from 'svelte';
  import { said, web, type Friends, type Invitation, type Person } from '@/lib/api';
  import Confirm from '@/lib/Confirm.svelte';
  import { day } from '@/lib/format';
  import Notice from '@/lib/Notice.svelte';
  import Page from '@/lib/Page.svelte';
  import { session } from '@/lib/state.svelte';

  let list = $state<Friends | null>(null);
  let invitations = $state<Invitation[]>([]);
  let name = $state('');
  let error = $state('');
  let notice = $state('');
  let busy = $state(false);

  async function load() {
    [list, invitations] = await Promise.all([web<Friends>('GET', '/friends'), web<Invitation[]>('GET', '/invitations')]);
    session.asked = list.asked.length;
  }
  onMount(() => {
    load().catch((e) => (error = said(e)));
    const timer = setInterval(() => document.hidden || busy || load().catch(() => {}), 15_000);
    return () => clearInterval(timer);
  });

  async function change(work: () => Promise<unknown>, done = '') {
    busy = true;
    error = notice = '';
    try {
      await work();
      await load();
      notice = done;
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }
  function ask(event: SubmitEvent) {
    event.preventDefault();
    const username = name.trim();
    change(async () => {
      await web('POST', '/friends', { username });
      name = '';
    }, `You have asked ${username}.`);
  }
  const accept = (one: Person) => change(() => web('PUT', `/friends/${one.id}`), `${one.username} is your friend now.`);
  const end = (one: Person) => change(() => web('DELETE', `/friends/${one.id}`));
</script>

<Page title="Friends" text="Friends can enter the rooms that you open to them. Invite them in the room panel of kod, and the invitation shows up in theirs.">
  <div class="max-w-md space-y-10">
    <form class="space-y-3" onsubmit={ask}>
      <label class="block text-sm font-medium" for="friend">Add a friend</label>
      <div class="flex gap-2">
        <input id="friend" class="input" placeholder="Username" bind:value={name} required maxlength={64} autocapitalize="none" spellcheck="false" autocomplete="off" />
        <button class="btn btn-main" disabled={busy}>Ask</button>
      </div>
      {#if error}<Notice>{error}</Notice>{/if}
      {#if notice}<Notice kind="ok">{notice}</Notice>{/if}
    </form>

    {#if !list}
      {#if !error}<div class="h-40 animate-pulse rounded-lg bg-layer" role="status"><span class="sr-only">Loading</span></div>{/if}
    {:else}
      {#if list.asked.length}
        <section aria-labelledby="asked">
          <h2 id="asked" class="text-lg">Want to be your friend</h2>
          <ul class="rows mt-3 border-y border-line">
            {#each list.asked as one (one.id)}
              <li class="flex min-h-13 items-center gap-2 py-2">
                <span class="min-w-0 flex-1 truncate">{one.username}</span>
                <button class="btn btn-small btn-main" disabled={busy} aria-label="Accept {one.username}" onclick={() => accept(one)}>Accept</button>
                <button class="btn btn-small" disabled={busy} aria-label="Refuse {one.username}" onclick={() => end(one)}>Refuse</button>
              </li>
            {/each}
          </ul>
        </section>
      {/if}
      {#if invitations.length}
        <section aria-labelledby="invitations">
          <h2 id="invitations" class="text-lg">Invitations to rooms</h2>
          <p class="mt-1 text-muted">Open kod to join. Only it can read them, so this page doesn't know what the project is called.</p>
          <ul class="rows mt-3 border-y border-line">
            {#each invitations as one (one.room)}
              <li class="flex min-h-13 items-center justify-between gap-2 py-2">
                <span class="min-w-0 truncate">{one.from.username} <span class="text-sm text-muted">{day(one.created)}</span></span>
                <button class="btn btn-small" disabled={busy} aria-label="Refuse the invitation of {one.from.username}" onclick={() => change(() => web('DELETE', `/invitations/${one.room}`))}>Refuse</button>
              </li>
            {/each}
          </ul>
        </section>
      {/if}
      <section aria-labelledby="friends">
        <h2 id="friends" class="text-lg">Your friends</h2>
        {#if list.friends.length}
          <ul class="rows mt-3 border-y border-line">
            {#each list.friends as one (one.id)}
              <li class="flex min-h-13 flex-wrap items-center justify-between gap-2 py-2">
                <span class="min-w-0 truncate">{one.username}</span>
                <Confirm label="Remove {one.username}" short="Remove" question="They have to leave rooms for friends." disabled={busy} onyes={() => end(one)} />
              </li>
            {/each}
          </ul>
        {:else}
          <p class="mt-1 text-muted">Nobody yet. Ask somebody by their username, and they decide here.</p>
        {/if}
      </section>
      {#if list.waiting.length}
        <section aria-labelledby="waiting">
          <h2 id="waiting" class="text-lg">You have asked</h2>
          <ul class="rows mt-3 border-y border-line">
            {#each list.waiting as one (one.id)}
              <li class="flex min-h-13 items-center justify-between gap-2 py-2">
                <span class="min-w-0 truncate">{one.username}</span>
                <button class="btn btn-small" disabled={busy} aria-label="Take back the request to {one.username}" onclick={() => end(one)}>Take back</button>
              </li>
            {/each}
          </ul>
        </section>
      {/if}
    {/if}
  </div>
</Page>
