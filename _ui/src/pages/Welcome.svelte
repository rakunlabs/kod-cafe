<script lang="ts">
  import { said, web } from '@/lib/api';
  import Field from '@/lib/Field.svelte';
  import Notice from '@/lib/Notice.svelte';
  import Small from '@/lib/Small.svelte';
  import { session } from '@/lib/state.svelte';

  const who = web<{ provider: string; account: string; username: string }>('GET', '/welcome').then((who) => {
    username = who.username;
    return who;
  });
  const label = (name: string) => session.info!.providers.find((one) => one.name === name)?.label ?? name;
  let username = $state('');
  let error = $state('');
  let busy = $state(false);

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = '';
    try {
      const { next } = await web<{ next: string }>('POST', '/welcome', { username });
      location.assign(next);
    } catch (e) {
      error = said(e);
      busy = false;
    }
  }
</script>

{#await who}
  <Small title="Choose a username" />
{:then { provider, account }}
  <Small title="Choose a username" text="You are signed in at {label(provider)} as {account}, and this makes a new account for you here.">
    <form class="space-y-4" onsubmit={submit}>
      <!-- svelte-ignore a11y_autofocus -->
      <Field label="Username" bind:value={username} required minlength={2} maxlength={64} autocomplete="username" autocapitalize="none" spellcheck="false" autofocus hint="Others see it in a room, and it can't change later." />
      {#if error}<Notice>{error}</Notice>{/if}
      <button class="btn btn-main w-full" disabled={busy}>Create account</button>
    </form>
    <p class="text-sm text-muted">Do you have an account here already? <a class="link" href="/login?redirect_path=/account">Sign in to it</a>, and connect {label(provider)} there.</p>
  </Small>
{:catch e}
  <Small title="Choose a username">
    <Notice>{said(e)}</Notice>
    <a class="btn" href="/login">Back to sign in</a>
  </Small>
{/await}
