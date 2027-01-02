<script lang="ts">
  import { said, web } from '@/lib/api';
  import Field from '@/lib/Field.svelte';
  import Notice from '@/lib/Notice.svelte';
  import { session } from '@/lib/state.svelte';

  let { password: needsPassword }: { password: boolean } = $props();
  let asking = $state(false);
  let second = $state(false);
  let username = $state('');
  let password = $state('');
  let code = $state('');
  let error = $state('');
  let busy = $state(false);

  async function begin() {
    error = '';
    try {
      second = (await web<{ on: boolean }>('GET', '/second')).on;
      asking = true;
    } catch (e) {
      error = said(e);
    }
  }
  async function submit(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = '';
    try {
      await web('POST', '/leave', { username: username.trim(), password, code });
      location.assign('/');
    } catch (e) {
      error = said(e);
      busy = false;
    }
  }
</script>

<section aria-labelledby="leave">
  <h2 id="leave" class="text-lg">Your data</h2>
  <p class="mt-1 text-muted">All that this server knows about you, as a file. <a class="link" href="/privacy">What that is</a></p>
  <a class="btn mt-4" rel="external" href="/api/web/download" download>Download</a>

  <h3 class="mt-8 font-medium">Delete your account</h3>
  <p class="mt-1 text-muted">Your rooms, friends and invitations go with it, and your rooms close. Your files stay on your computer. This can't be undone, and somebody else can take your username.</p>
  {#if asking}
    <form class="mt-4 space-y-4" onsubmit={submit}>
      <Field label="Type your username to go on" bind:value={username} required autocomplete="off" autocapitalize="none" spellcheck="false" />
      {#if needsPassword}<Field label="Your password" type="password" bind:value={password} required autocomplete="current-password" />{/if}
      {#if second}<Field label="Code" bind:value={code} required autocomplete="one-time-code" spellcheck="false" hint="From the app, or a recovery code." />{/if}
      {#if error}<Notice>{error}</Notice>{/if}
      <div class="flex gap-2">
        <button class="btn btn-danger" disabled={busy || username.trim() !== session.me?.username}>Delete my account</button>
        <button type="button" class="btn" onclick={() => { asking = false; username = password = code = error = ''; }}>Cancel</button>
      </div>
    </form>
  {:else}
    {#if error}<div class="mt-3"><Notice>{error}</Notice></div>{/if}
    <button class="btn btn-small btn-danger mt-4" onclick={begin}>Delete my account</button>
  {/if}
</section>
