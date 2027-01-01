<script lang="ts">
  import { said, web } from '@/lib/api';
  import Notice from '@/lib/Notice.svelte';
  import Small from '@/lib/Small.svelte';
  import { go, load } from '@/lib/state.svelte';

  const token = location.hash.slice(1);
  const link = web<{ email: string }>('POST', '/email/link', { token });
  let error = $state('');
  let busy = $state(false);

  async function use() {
    busy = true;
    error = '';
    try {
      await web('POST', '/email/confirm', { token });
      await load();
      go('/account');
    } catch (e) {
      error = said(e);
      busy = false;
    }
  }
</script>

{#await link}
  <Small title="Use this address?" />
{:then { email }}
  <Small title="Use this address?" text={email}>
    {#if error}<Notice>{error}</Notice>{/if}
    <button class="btn btn-main" disabled={busy} onclick={use}>Use it</button>
  </Small>
{:catch e}
  <Small title="Use this address?">
    <Notice>{said(e)}</Notice>
    <a class="btn" href="/account">Your account</a>
  </Small>
{/await}
