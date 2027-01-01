<script lang="ts">
  import { onMount } from 'svelte';
  import { encode } from 'uqr';
  import { said, web } from '@/lib/api';
  import Field from '@/lib/Field.svelte';
  import Notice from '@/lib/Notice.svelte';
  import { session } from '@/lib/state.svelte';

  /** `password` says whether the owner has to enter it first. */
  let { password: needsPassword }: { password: boolean } = $props();

  type Setup = { secret: string; url: string; setup: string };
  let now = $state<{ on: boolean; codes: number } | null>(null);
  let doing = $state<'' | 'start' | 'scan' | 'renew' | 'off'>('');
  let setup = $state<Setup | null>(null);
  let codes = $state<string[]>([]);
  let password = $state('');
  let code = $state('');
  let error = $state('');
  let copied = $state(false);
  let busy = $state(false);

  const qr = $derived.by(() => {
    if (!setup) return null;
    const { data, size } = encode(setup.url, { ecc: 'M', border: 3 });
    return { size, path: data.map((row, y) => row.map((dark, x) => (dark ? `M${x} ${y}h1v1h-1z` : '')).join('')).join('') };
  });

  const load = async () => (now = await web('GET', '/second'));
  onMount(() => run(load));

  async function run(work: () => Promise<unknown>) {
    busy = true;
    error = '';
    try {
      await work();
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }

  function begin(what: typeof doing) {
    doing = what;
    codes = [];
    setup = null;
    password = code = error = '';
    if (what === 'start' && !needsPassword) propose();
  }
  const propose = () =>
    run(async () => {
      setup = await web<Setup>('POST', '/second/setup', { password });
      password = '';
      doing = 'scan';
    });
  const send = () =>
    run(async () => {
      if (doing === 'off') await web('POST', '/second/off', { code });
      else codes = (await web<{ codes: string[] }>('POST', doing === 'scan' ? '/second' : '/second/codes', { code, setup: setup?.setup })).codes;
      setup = null;
      code = doing = '';
      copied = false;
      await load();
    });
  const submit = (event: SubmitEvent) => {
    event.preventDefault();
    if (doing === 'start') propose();
    else send();
  };
  const copy = () => run(() => navigator.clipboard.writeText(codes.join('\n')).then(() => (copied = true)));
</script>

<section aria-labelledby="second">
  <h2 id="second" class="text-lg">Two-step sign-in</h2>
  <p class="mt-1 text-muted">
    {#if now?.on}It is on. You have {now.codes} recovery {now.codes === 1 ? 'code' : 'codes'} left.
    {:else}Asks for a code from an app on your phone each time you sign in, so a stolen password is not enough.{/if}
  </p>

  {#if codes.length}
    <div class="mt-4 space-y-3">
      <Notice kind="warn">Save these recovery codes now, you can't see them again. Each one works once in place of the app, if you lose your phone.</Notice>
      <ul class="grid grid-cols-1 gap-x-6 gap-y-1 rounded-md bg-layer px-4 py-3 font-mono text-sm sm:grid-cols-2">{#each codes as one (one)}<li>{one}</li>{/each}</ul>
      <div class="flex flex-wrap gap-2">
        <button class="btn" onclick={copy}>{copied ? 'Copied' : 'Copy'}</button>
        <a class="btn" download="{session.info!.name}-recovery-codes.txt" href="data:text/plain;charset=utf-8,{encodeURIComponent(`Recovery codes of ${session.me!.username} at ${session.info!.name}\n\n${codes.join('\n')}\n`)}">Download</a>
        <button class="btn btn-main" onclick={() => (codes = [])}>I have saved them</button>
      </div>
      {#if error}<Notice>{error}</Notice>{/if}
    </div>
  {:else if doing && !(doing === 'start' && !needsPassword)}
    <form class="mt-4 space-y-4" onsubmit={submit}>
      {#if doing === 'start'}
        <input class="hidden" autocomplete="username" value={session.me!.username} readonly tabindex="-1" aria-hidden="true" />
        <Field label="Your password" type="password" bind:value={password} required autocomplete="current-password" />
      {:else}
        {#if setup && qr}
          <p>Scan this with an authenticator app, and enter the code that it shows.</p>
          <svg class="w-52 rounded-md border border-line" viewBox="0 0 {qr.size} {qr.size}" shape-rendering="crispEdges" role="img" aria-label="QR code for the app"><path fill="#ffffff" d="M0 0h{qr.size}v{qr.size}H0z" /><path fill="#000000" d={qr.path} /></svg>
          <div>
            <p class="text-[13px] text-muted">If you can't scan it, enter this key in the app:</p>
            <code class="mt-1 block rounded-md bg-layer px-3 py-2 font-mono text-[13px] break-all select-all">{setup.secret}</code>
          </div>
        {/if}
        <Field label="Code" bind:value={code} required autocomplete="one-time-code" inputmode={doing === 'scan' ? 'numeric' : 'text'} spellcheck="false" hint={doing === 'scan' ? undefined : 'From the app, or a recovery code.'} />
      {/if}
      {#if error}<Notice>{error}</Notice>{/if}
      <div class="flex gap-2">
        <button class="btn {doing === 'off' ? 'btn-danger' : 'btn-main'}" disabled={busy}>{{ start: 'Continue', scan: 'Turn on', renew: 'Make new codes', off: 'Turn off' }[doing]}</button>
        <button type="button" class="btn" onclick={() => begin('')}>Cancel</button>
      </div>
    </form>
  {:else}
    {#if error}<div class="mt-4"><Notice>{error}</Notice></div>{/if}
    {#if now}
      <div class="mt-4 flex flex-wrap gap-2">
        {#if now.on}
          <button class="btn" onclick={() => begin('renew')}>New recovery codes</button>
          <button class="btn btn-danger" onclick={() => begin('off')}>Turn off</button>
        {:else}
          <button class="btn" disabled={busy} onclick={() => begin('start')}>Turn on</button>
        {/if}
      </div>
    {/if}
  {/if}
</section>
