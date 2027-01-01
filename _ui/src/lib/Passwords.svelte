<script lang="ts">
  import { onMount } from 'svelte';
  import { said, web } from '@/lib/api';
  import Notice from '@/lib/Notice.svelte';
  import { load } from '@/lib/state.svelte';

  type Mode = 'shown' | 'hidden' | 'off';
  let now = $state<{ mode: Mode; forced: boolean; address: string } | null>(null);
  let mode = $state<Mode>('shown');
  let error = $state('');
  let notice = $state('');
  let busy = $state(false);

  const choices: { mode: Mode; label: string; text: string }[] = [
    { mode: 'shown', label: 'On the sign-in page', text: 'Everybody sees the form.' },
    { mode: 'hidden', label: 'Only at its own address', text: 'The sign-in page shows only the providers.' },
    { mode: 'off', label: 'Off', text: 'Nobody can sign in with a password, also not administrators.' },
  ];

  async function read() {
    now = await web('GET', '/admin/passwords');
    mode = now!.mode;
  }
  onMount(() => read().catch((e) => (error = said(e))));

  async function save(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = notice = '';
    try {
      await web('PUT', '/admin/passwords', { mode });
      await Promise.all([read(), load()]);
      notice = 'Saved.';
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }
</script>

<section class="mt-12 max-w-md" aria-labelledby="passwords">
  <h2 id="passwords" class="text-lg">Username and password</h2>
  {#if now}
    <form class="mt-4 space-y-4" onsubmit={save}>
      {#if now.forced}<Notice kind="warn">password_login in the settings of the server keeps it on the sign-in page, whatever you choose here.</Notice>{/if}
      <fieldset class="space-y-3">
        <legend class="sr-only">Signing in with a username and a password</legend>
        {#each choices as one (one.mode)}
          <label class="check"><input type="radio" name="passwords" value={one.mode} bind:group={mode} /><span>{one.label} <span class="block text-[13px] text-muted">{one.text}</span></span></label>
        {/each}
      </fieldset>
      {#if mode === 'hidden'}<code class="block rounded-md bg-layer px-3 py-2 font-mono text-[13px] break-all select-all">{now.address}</code>{/if}
      {#if error}<Notice>{error}</Notice>{/if}
      {#if notice}<Notice kind="ok">{notice}</Notice>{/if}
      <button class="btn" disabled={busy || mode === now.mode}>Save</button>
    </form>
  {:else if error}<div class="mt-4"><Notice>{error}</Notice></div>{/if}
</section>
