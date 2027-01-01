<script lang="ts">
  import { call, said } from '@/lib/api';
  import Notice from '@/lib/Notice.svelte';
  import Small from '@/lib/Small.svelte';
  import { loginFor, route, session } from '@/lib/state.svelte';

  type Asked = { client?: string; redirect_uri?: string; redirect?: string; error?: string };
  const query = Object.fromEntries(new URLSearchParams(route.query));
  const own = '/oauth/authorize' + route.query;
  const asked = call<Asked>('GET', '/oauth/authorize/info' + route.query).then((asked) => {
    if (asked.redirect) location.replace(asked.redirect);
    return asked;
  });
  let done = $state<'' | 'yes' | 'no'>('');
  let error = $state('');

  async function answer(approve: boolean) {
    error = '';
    done = approve ? 'yes' : 'no';
    try {
      const { redirect } = await call<{ redirect: string }>('POST', '/oauth/authorize', { ...query, approve });
      location.assign(redirect);
    } catch (e) {
      error = said(e);
      done = '';
    }
  }

  async function other() {
    await call('POST', '/logout');
    location.assign(loginFor(own));
  }
</script>

{#await asked}
  <Small title="Connect kod" />
{:then asked}
  {#if !asked.redirect}
    <Small title="Connect {asked.client}?" text="{asked.client} on this computer wants to use your account {session.me!.username}.">
      <ul class="rows border-y border-line text-sm">
        <li class="py-2.5">It can open rooms in your name, join others, and change who may enter yours.</li>
        <li class="py-2.5">It can't change your password or your address.</li>
      </ul>
      {#if error}<Notice>{error}</Notice>{/if}
      <div class="flex gap-2">
        <button class="btn btn-main flex-1" disabled={!!done} onclick={() => answer(true)}>Connect</button>
        <button class="btn" disabled={!!done} onclick={() => answer(false)}>Cancel</button>
      </div>
      <p class="text-sm text-muted">Only connect if you have just asked for it in kod. <button class="link" onclick={other}>Use another account</button></p>
    </Small>
  {/if}
{:catch e}
  <Small title="Connect kod">
    <Notice>{said(e)}</Notice>
    <p class="text-sm text-muted">Start again from kod.</p>
  </Small>
{/await}
