<script lang="ts">
  import { said, web } from '@/lib/api';
  import Field from '@/lib/Field.svelte';
  import Notice from '@/lib/Notice.svelte';
  import Small from '@/lib/Small.svelte';

  let { what }: { what: 'signup' | 'reset' } = $props();
  const token = location.hash.slice(1);
  const again = $derived(what === 'signup' ? '/signup' : '/forgot');
  const title = $derived(what === 'signup' ? 'Create an account' : 'Choose a new password');

  // svelte-ignore state_referenced_locally
  const link = web<{ email?: string; username?: string }>('POST', `/${what}/link`, { token });
  let username = $state('');
  let password = $state('');
  let error = $state('');
  let busy = $state(false);

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = '';
    try {
      const path = what === 'signup' ? '/signup/confirm' : '/reset';
      const { next } = await web<{ next: string }>('POST', path, { token, username, password });
      location.assign(next);
    } catch (e) {
      error = said(e);
      busy = false;
    }
  }
</script>

{#await link}
  <Small {title} />
{:then { email, username: known }}
  <Small {title} text={what === 'signup' ? `For ${email}.` : 'You are signed out everywhere else, also in kod.'}>
    <form class="space-y-4" onsubmit={submit}>
      {#if what === 'signup'}
        <!-- svelte-ignore a11y_autofocus -->
        <Field label="Username" bind:value={username} required minlength={2} maxlength={64} autocomplete="username" autocapitalize="none" spellcheck="false" autofocus hint="Others see it in a room, and it can't change later." />
      {:else}
        <Field label="Username" value={known} readonly autocomplete="username" />
      {/if}
      <Field label={what === 'signup' ? 'Password' : 'New password'} type="password" bind:value={password} required minlength={8} autocomplete="new-password" hint="At least 8 characters." />
      {#if error}<Notice>{error}</Notice>{/if}
      <button class="btn btn-main w-full" disabled={busy}>{what === 'signup' ? 'Create account' : 'Save password'}</button>
    </form>
  </Small>
{:catch e}
  <Small {title}>
    <Notice>{said(e)}</Notice>
    <a class="btn" href={again}>Ask for a new link</a>
  </Small>
{/await}
