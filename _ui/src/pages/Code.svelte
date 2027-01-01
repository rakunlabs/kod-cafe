<script lang="ts">
  import { said, web } from '@/lib/api';
  import Field from '@/lib/Field.svelte';
  import Notice from '@/lib/Notice.svelte';
  import Small from '@/lib/Small.svelte';

  let recovery = $state(false);
  let code = $state('');
  let error = $state('');
  let busy = $state(false);

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = '';
    try {
      const { next } = await web<{ next: string }>('POST', '/code', { code });
      location.assign(next + location.hash);
    } catch (e) {
      error = said(e);
      code = '';
      busy = false;
    }
  }
</script>

<Small title={recovery ? 'Enter a recovery code' : 'Enter the code'} text={recovery ? 'One of those that you saved when you turned on two-step sign-in. Each works once.' : 'Your authenticator app shows it.'}>
  <form class="space-y-4" onsubmit={submit}>
    {#key recovery}
      <!-- svelte-ignore a11y_autofocus -->
      <Field label={recovery ? 'Recovery code' : 'Code'} bind:value={code} name="code" required inputmode={recovery ? 'text' : 'numeric'} autocomplete={recovery ? 'off' : 'one-time-code'} autocapitalize="none" spellcheck="false" autofocus />
    {/key}
    {#if error}<Notice>{error}</Notice>{/if}
    <button class="btn btn-main w-full" disabled={busy}>Sign in</button>
  </form>
  <div class="flex flex-wrap justify-between gap-x-4 gap-y-1 text-sm">
    <button class="link" onclick={() => { recovery = !recovery; code = error = ''; }}>{recovery ? 'Use the app' : 'Use a recovery code'}</button>
    <a class="link" href="/login">Back to sign in</a>
  </div>
</Small>
