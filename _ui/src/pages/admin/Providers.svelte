<script lang="ts">
  import { onMount } from 'svelte';
  import { said, web } from '@/lib/api';
  import Confirm from '@/lib/Confirm.svelte';
  import Field from '@/lib/Field.svelte';
  import Notice from '@/lib/Notice.svelte';
  import Page from '@/lib/Page.svelte';
  import Passwords from '@/lib/Passwords.svelte';

  type Provider = { name: string; label: string; kind: string; issuer: string; client_id: string; secret_in_body: boolean; enabled: boolean; signup: boolean; domains: string[]; callback: string };
  const kinds = {
    google: { text: 'Google', kind: 'oidc', issuer: 'https://accounts.google.com' },
    github: { text: 'GitHub', kind: 'github', issuer: '' },
    other: { text: 'Another one with OpenID Connect', kind: 'oidc', issuer: '' },
  };
  const empty = () => ({ name: 'google', label: 'Google', issuer: '', client_id: '', secret: '', secret_in_body: false, enabled: true, signup: true, domains: '' });

  let list = $state<Provider[] | null>(null);
  let callback = $state('');
  let error = $state('');
  let busy = $state(false);
  let adding = $state(false);
  let editing = $state('');
  let which = $state<keyof typeof kinds>('google');
  let form = $state(empty());

  async function load() {
    try {
      const answer = await web<{ providers: Provider[]; callback: string }>('GET', '/admin/providers');
      list = answer.providers;
      callback = answer.callback;
    } catch (e) {
      error = said(e);
    }
  }
  onMount(load);

  function choose() {
    form.name = which === 'other' ? '' : which;
    form.label = which === 'other' ? '' : kinds[which].text;
  }
  function add() {
    which = 'google';
    form = empty();
    adding = true;
    editing = error = '';
  }
  function edit(one: Provider) {
    form = { ...one, secret: '', domains: one.domains.join(', ') };
    editing = one.name;
    adding = false;
    error = '';
  }
  async function change(work: () => Promise<unknown>) {
    busy = true;
    error = '';
    try {
      await work();
      adding = false;
      editing = '';
      await load();
    } catch (e) {
      error = said(e);
    } finally {
      busy = false;
    }
  }
  function save(event: SubmitEvent) {
    event.preventDefault();
    const body = { ...form, label: form.label || form.name, domains: form.domains.split(/[\s,]+/).filter(Boolean) };
    change(() => (editing ? web('PUT', `/admin/providers/${editing}`, body) : web('POST', '/admin/providers', { ...body, kind: kinds[which].kind, issuer: kinds[which].issuer || form.issuer })));
  }
</script>

{#snippet fields()}
  <form class="max-w-md space-y-4" onsubmit={save}>
    {#if adding}
      <div>
        <label class="mb-1 block text-sm font-medium" for="kind">Provider</label>
        <select id="kind" class="input" bind:value={which} onchange={choose}>
          {#each Object.entries(kinds) as [name, kind] (name)}<option value={name}>{kind.text}</option>{/each}
        </select>
      </div>
      <Field label="Name" bind:value={form.name} required pattern="[a-z0-9][a-z0-9\-]*" maxlength={32} autocomplete="off" hint="Small letters, digits and -. It is in the callback address, and can't change later." />
      {#if which !== 'google'}
        <Field label="Address" type="url" bind:value={form.issuer} required={which === 'other'} autocomplete="off" hint={which === 'github' ? 'Only for a GitHub server of your own.' : 'Such as https://id.example.com/realms/main'} />
      {/if}
    {/if}
    <div>
      <p class="text-sm font-medium">Callback address</p>
      <p class="text-[13px] text-muted">The provider asks for it when you make the OAuth client there.</p>
      <code class="mt-1 block rounded-md bg-layer px-3 py-2 font-mono text-[13px] break-all select-all">{callback.replace('NAME', form.name || 'NAME')}</code>
    </div>
    <Field label="Label" bind:value={form.label} required autocomplete="off" hint="For the button on the sign-in page." />
    <Field label="Client ID" bind:value={form.client_id} required autocomplete="off" />
    <Field label="Client secret" type="password" bind:value={form.secret} required={adding} autocomplete="new-password" hint={adding ? undefined : 'Empty to keep the one that is saved.'} />
    <Field label="Email domains" bind:value={form.domains} autocomplete="off" hint="Only these may sign in, such as example.com. Empty for all." />
    <label class="check"><input type="checkbox" bind:checked={form.signup} /><span>People without an account can make one</span></label>
    <label class="check"><input type="checkbox" bind:checked={form.enabled} /><span>Show it on the sign-in page</span></label>
    <label class="check"><input type="checkbox" bind:checked={form.secret_in_body} /><span>Send the secret in the body <span class="text-muted">If the provider refuses it otherwise.</span></span></label>
    {#if error}<Notice>{error}</Notice>{/if}
    <div class="flex gap-2">
      <button class="btn btn-main" disabled={busy}>{adding ? 'Add provider' : 'Save'}</button>
      <button type="button" class="btn" onclick={() => { adding = false; editing = error = ''; }}>Cancel</button>
    </div>
  </form>
{/snippet}

<Page title="Sign-in" text="People can sign in with an account that they have somewhere else, or with a username and a password.">
  {#snippet actions()}
    {#if list && !adding}<button class="btn btn-main" onclick={add}>Add provider</button>{/if}
  {/snippet}
  {#if error && !adding && !editing}<div class="mb-5"><Notice>{error}</Notice></div>{/if}
  {#if adding}<div class="mb-10">{@render fields()}</div>{/if}
  {#if list?.length}
    <ul class="rows border-y border-line">
      {#each list as one (one.name)}
        <li class="py-3">
          <div class="flex items-center gap-4">
            <span class="min-w-0 flex-1"><span class="font-medium">{one.label}</span> <span class="block truncate text-[13px] text-muted">{one.issuer}</span></span>
            {#if !one.enabled}<span class="text-sm text-muted">Off</span>{/if}
            {#if editing !== one.name}<button class="btn btn-small" aria-label="Edit {one.label}" onclick={() => edit(one)}>Edit</button>{/if}
          </div>
          {#if editing === one.name}
            <div class="mt-5 mb-3 space-y-6">
              {@render fields()}
              <Confirm label="Delete {one.label}" question="Who has connected it can't sign in with it any more, also if you add it again." disabled={busy} onyes={() => change(() => web('DELETE', `/admin/providers/${one.name}`))} />
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {:else if list && !adding}
    <p class="max-w-[60ch] text-muted">There is no provider yet.</p>
  {/if}
  <Passwords />
</Page>
