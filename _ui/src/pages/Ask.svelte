<script lang="ts">
  import { said, web } from '@/lib/api';
  import Field from '@/lib/Field.svelte';
  import Notice from '@/lib/Notice.svelte';
  import Small from '@/lib/Small.svelte';
  import { route, safe, session } from '@/lib/state.svelte';

  let { what }: { what: 'signup' | 'forgot' } = $props();
  const next = safe(new URLSearchParams(route.query).get('next'));
  const possible = $derived(what === 'signup' ? session.info!.signup === 'mail' : session.info!.mail);
  const words = $derived(
    what === 'signup'
      ? { title: 'Create an account', text: 'You get a mail with a link, and choose your username and password there.', not: 'New accounts are not possible here right now.' }
      : { title: 'Forgot your password?', text: 'You get a mail with your username, and a link to choose a new password.', not: 'This server sends no mails. Ask the administrator for a new password.' },
  );

  let email = $state('');
  let sent = $state('');
  let error = $state('');
  let busy = $state(false);

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = '';
    try {
      await web('POST', '/' + what, { email: email.trim(), next });
      sent = email.trim();
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }
</script>

{#if sent}
  <Small title="Look into your mails" text="There is a mail for {sent} in a moment. Open the link in it in this browser.">
    <p class="text-sm text-muted">If it doesn't come, look into the spam folder, or <button class="link" onclick={() => (sent = '')}>try another address</button>.</p>
  </Small>
{:else if !possible}
  <Small title={words.title} text={words.not}><a class="btn" href="/login">Back to sign in</a></Small>
{:else}
  <Small title={words.title} text={words.text}>
    <form class="space-y-4" onsubmit={submit}>
      <!-- svelte-ignore a11y_autofocus -->
      <Field label="Email address" type="email" bind:value={email} required autocomplete="email" autofocus />
      {#if error}<Notice>{error}</Notice>{/if}
      <button class="btn btn-main w-full" disabled={busy}>Send link</button>
    </form>
    <p class="text-sm"><a class="link" href="/login{next ? '?redirect_path=' + encodeURIComponent(next) : ''}">Back to sign in</a></p>
  </Small>
{/if}
