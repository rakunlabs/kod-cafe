<script lang="ts">
  import { RectangleEllipsis } from '@lucide/svelte';
  import { onMount } from 'svelte';
  import { call, said, web, type Connection } from '@/lib/api';
  import Brand from '@/lib/Brand.svelte';
  import Computers from '@/lib/Computers.svelte';
  import Confirm from '@/lib/Confirm.svelte';
  import Field from '@/lib/Field.svelte';
  import Leave from '@/lib/Leave.svelte';
  import Notice from '@/lib/Notice.svelte';
  import Page from '@/lib/Page.svelte';
  import Second from '@/lib/Second.svelte';
  import { load, route, session } from '@/lib/state.svelte';

  const me = $derived(session.me!);
  const passwords = $derived(session.info!.password !== 'off');
  const query = new URLSearchParams(route.query);
  let connections = $state<Connection[]>([]);
  const label = (name: string | null) => connections.find((one) => one.name === name)?.label ?? 'the provider';
  const problem = $derived(
    query.get('problem') === 'taken'
      ? `That account at ${label(query.get('provider'))} belongs to another one here.`
      : query.get('problem')
        ? `Connecting ${label(query.get('provider'))} didn't work. Try again.`
        : '',
  );

  let part = $state('');
  let error = $state('');
  let notice = $state('');
  let busy = $state(false);
  let email = $state('');
  let current = $state('');
  let password = $state('');
  let emailPassword = $state('');

  let invited = $state<boolean | null>(null);
  onMount(() => void web<{ on: boolean }>('GET', '/invitation-mail').then((now) => (invited = now.on), () => {}));
  function setInvited(event: Event) {
    const box = event.currentTarget as HTMLInputElement;
    const on = box.checked;
    run('invited', async () => {
      try {
        await web('PUT', '/invitation-mail', { on });
        invited = on;
      } catch (e) {
        box.checked = !on;
        throw e;
      }
    });
  }

  const list = async () => (connections = await web<Connection[]>('GET', '/connections'));
  onMount(() => run('connections', list));

  async function run(which: string, work: () => Promise<unknown>, done = '') {
    part = which;
    error = notice = '';
    busy = true;
    try {
      await work();
      notice = done;
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }

  const sendLink = (event: SubmitEvent) => {
    event.preventDefault();
    run('email', () => web('POST', '/email', { email: email.trim(), password: emailPassword }).then(() => (emailPassword = '')), `There is a mail for ${email.trim()} in a moment. Open the link in it in this browser.`);
  };
  const setPassword = (event: SubmitEvent) => {
    event.preventDefault();
    const work = async () => {
      await call('POST', '/api/account/password', { current, password });
      current = password = '';
      await load();
    };
    run('password', work, 'The password is changed. You are signed out everywhere else, also in kod.');
  };
  const connect = (name: string) => run('connections', async () => location.assign((await web<{ next: string }>('POST', `/connections/${name}`)).next));
  const disconnect = (name: string) => run('connections', () => web('DELETE', `/connections/${name}`).then(list));
</script>

{#snippet said_(which: string)}
  {#if part === which && error}<Notice>{error}</Notice>{/if}
  {#if part === which && notice}<Notice kind="ok">{notice}</Notice>{/if}
{/snippet}

<Page title={me.username} text="This is the name that others see in a room.">
  <div class="max-w-md space-y-12">
    {#if problem}<Notice>{problem}</Notice>{/if}

    {#if connections.length || (part === 'connections' && error)}
      <section aria-labelledby="ways">
        <h2 id="ways" class="text-lg">Ways to sign in</h2>
        <ul class="rows mt-3 border-y border-line">
          {#if me.has_password && passwords}<li class="flex min-h-13 items-center gap-3"><RectangleEllipsis size={18} aria-hidden="true" />Password</li>{/if}
          {#each connections as one (one.name)}
            <li class="flex min-h-13 items-center justify-between gap-3 py-2">
              <Brand brand={one.brand} />
              <span class="min-w-0 flex-1">{one.label}{#if one.connected}<span class="block truncate text-[13px] text-muted">{one.account}</span>{/if}</span>
              <button class="btn btn-small" disabled={busy} aria-label="{one.connected ? 'Disconnect' : 'Connect'} {one.label}" onclick={() => (one.connected ? disconnect(one.name) : connect(one.name))}>{one.connected ? 'Disconnect' : 'Connect'}</button>
            </li>
          {/each}
        </ul>
        <div class="mt-3">{@render said_('connections')}</div>
      </section>
    {/if}

    {#if session.info!.mail}
      <section aria-labelledby="email">
        <h2 id="email" class="text-lg">Email address</h2>
        <p class="mt-1 text-muted">{me.email ? me.email : "You have none yet. With one, you can get back in if you forget your password."}</p>
        <form class="mt-4 space-y-4" onsubmit={sendLink}>
          <Field label="New address" type="email" bind:value={email} required autocomplete="email" />
          {#if me.has_password && passwords}<Field label="Your password" type="password" bind:value={emailPassword} required autocomplete="current-password" />{/if}
          {@render said_('email')}
          <button class="btn" disabled={busy}>Send link</button>
        </form>
        {#if me.email && invited !== null}
          <label class="check mt-5"><input type="checkbox" checked={invited} disabled={busy} onchange={setInvited} /><span>Mail me when a friend invites me to a room</span></label>
          <div class="mt-3">{@render said_('invited')}</div>
        {/if}
      </section>
    {/if}

    {#if passwords}
    <section aria-labelledby="password">
      <h2 id="password" class="text-lg">{me.has_password ? 'Password' : 'Add a password'}</h2>
      <form class="mt-4 space-y-4" onsubmit={setPassword}>
        <input class="hidden" autocomplete="username" value={me.username} readonly tabindex="-1" aria-hidden="true" />
        {#if me.has_password}<Field label="Current password" type="password" bind:value={current} required autocomplete="current-password" />{/if}
        <Field label="New password" type="password" bind:value={password} required minlength={8} autocomplete="new-password" hint="At least 8 characters." />
        {@render said_('password')}
        <button class="btn" disabled={busy}>Save password</button>
      </form>
    </section>
    {/if}

    <Second password={me.has_password && passwords} />

    <Computers />

    <section aria-labelledby="signout">
      <h2 id="signout" class="text-lg">Other computers</h2>
      <p class="mt-1 mb-4 text-muted">Ends all other sessions, and disconnects kod on every computer. Rooms that are open now stay open until their connection breaks.</p>
      <Confirm label="Sign out everywhere else" question="kod has to sign in again then." disabled={busy} onyes={() => run('signout', () => web('POST', '/signout'), 'Done. Only this browser is signed in.')} />
      <div class="mt-3">{@render said_('signout')}</div>
    </section>

    <Leave password={me.has_password && passwords} />
  </div>
</Page>
