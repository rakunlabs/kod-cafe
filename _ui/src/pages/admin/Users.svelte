<script lang="ts">
  import { onMount } from 'svelte';
  import { call, said, web } from '@/lib/api';
  import Confirm from '@/lib/Confirm.svelte';
  import Field from '@/lib/Field.svelte';
  import { day, many } from '@/lib/format';
  import Notice from '@/lib/Notice.svelte';
  import Page from '@/lib/Page.svelte';
  import { can, session } from '@/lib/state.svelte';

  type User = { id: string; username: string; name?: string; email?: string; roles: string[]; disabled?: boolean; created_at: string };
  type Role = { name: string; description?: string };
  const api = '/api/admin/users';
  const most = 50;

  let users = $state<User[] | null>(null);
  let roles = $state<Role[]>([]);
  let second = $state<string[]>([]);
  let query = $state('');
  let role = $state('');
  let page = $state(0);
  let total = $state(0);
  let error = $state('');
  let busy = $state(false);
  let dialog: HTMLDialogElement;
  let editing = $state<User | null>(null);
  let form = $state({ username: '', email: '', password: '', roles: [] as string[], disabled: false });
  let formError = $state('');

  // Answers can come in another order than the questions.
  let asked = 0;
  async function load() {
    const mine = ++asked;
    try {
      const answer = await call<{ users: User[]; total: number }>('GET', `${api}?${new URLSearchParams({ text: query.trim(), role, offset: String(page * most), limit: String(most) })}`);
      const ids = new URLSearchParams(answer.users.map((user) => ['id', user.id]));
      const marked = answer.users.length ? await web<string[]>('GET', '/admin/second?' + ids) : [];
      if (mine !== asked) return;
      // The last one of the last page can be gone.
      if (!answer.users.length && page > 0) {
        page = Math.max(0, Math.ceil(answer.total / most) - 1);
        return load();
      }
      users = answer.users;
      total = answer.total;
      second = marked;
      error = '';
    } catch (e) {
      if (mine === asked) error = said(e);
    }
  }
  onMount(() => {
    load();
    call<Role[]>('GET', api + '/roles').then((all) => (roles = all), (e) => (error = said(e)));
    return () => clearTimeout(timer);
  });

  let timer: ReturnType<typeof setTimeout> | undefined;
  function search(after = 250) {
    clearTimeout(timer);
    timer = setTimeout(() => {
      page = 0;
      load();
    }, after);
  }
  function turn(by: number) {
    page += by;
    load().then(() => scrollTo(0, 0));
  }

  function open(user: User | null) {
    editing = user;
    form = { username: user?.username ?? '', email: user?.email ?? '', password: '', roles: user ? [...user.roles] : ['user'], disabled: !!user?.disabled };
    formError = '';
    dialog.showModal();
  }

  async function change(work: () => Promise<unknown>) {
    busy = true;
    formError = '';
    try {
      await work();
      dialog.close();
      await load();
    } catch (e) {
      formError = said(e);
    } finally {
      busy = false;
    }
  }

  function save(event: SubmitEvent) {
    event.preventDefault();
    const { password, ...rest } = form;
    const body = { ...rest, username: rest.username.trim(), email: rest.email.trim(), ...(password ? { password } : {}) };
    change(() => (editing ? call('PATCH', `${api}/${editing.id}`, body) : call('POST', api, body)));
  }
</script>

<Page title="Users" text={users ? undefined : 'Everybody with an account on this server.'}>
  {#snippet actions()}
    {#if can('users:write')}<button class="btn btn-main" onclick={() => open(null)}>New user</button>{/if}
  {/snippet}
  {#if error}<Notice>{error}</Notice>{/if}
  {#if users}
    <div class="mb-4 flex gap-3">
      <input class="input min-w-0 flex-1" type="search" aria-label="Find users" placeholder="Find by name or address" bind:value={query} oninput={() => search()} />
      <select class="input w-auto" aria-label="Role" bind:value={role} onchange={() => search(0)}><option value="">All roles</option>{#each roles as one (one.name)}<option value={one.name}>{one.name}</option>{/each}</select>
    </div>
    <ul class="rows border-y border-line">
      {#each users as user (user.id)}
        <li class="flex flex-wrap items-center gap-x-4 gap-y-1 py-2.5">
          <span class="min-w-0 flex-1 basis-48">
            <span class="block truncate font-medium {user.disabled ? 'text-muted line-through' : ''}">{user.username}</span>
            {#if user.email}<span class="block truncate text-[13px] text-muted">{user.email}</span>{/if}
          </span>
          <span class="text-sm text-muted">{[...user.roles, second.includes(user.id) ? 'two-step' : '', user.disabled ? 'disabled' : ''].filter(Boolean).join(', ')}</span>
          <span class="text-sm text-muted tabular-nums">{day(user.created_at)}</span>
          {#if can('users:write')}<button class="btn btn-small" aria-label="Edit {user.username}" onclick={() => open(user)}>Edit</button>{/if}
        </li>
      {:else}
        <li class="py-6 text-muted">Nobody fits.</li>
      {/each}
    </ul>
    <div class="mt-3 flex min-h-8 items-center justify-between gap-3">
      <p class="text-sm text-muted tabular-nums" role="status">{total > most ? `${page * most + 1} to ${page * most + users.length} of ${total}` : many(total, 'user')}</p>
      {#if total > most}
        <div class="flex gap-2">
          <button class="btn btn-small" disabled={page === 0} onclick={() => turn(-1)}>Previous</button>
          <button class="btn btn-small" disabled={(page + 1) * most >= total} onclick={() => turn(1)}>Next</button>
        </div>
      {/if}
    </div>
  {:else if !error}
    <div class="h-40 animate-pulse rounded-lg bg-layer" role="status"><span class="sr-only">Loading</span></div>
  {/if}
</Page>

<dialog bind:this={dialog} class="m-auto w-[min(26rem,calc(100vw-2rem))] rounded-lg border border-line-strong bg-base p-6 text-text shadow-pop backdrop:bg-black/50" aria-labelledby="user-title">
  <h2 id="user-title" class="text-lg">{editing ? editing.username : 'New user'}</h2>
  <form class="mt-5 space-y-4" onsubmit={save}>
    <Field label="Username" bind:value={form.username} required minlength={2} maxlength={64} autocomplete="off" autocapitalize="none" spellcheck="false" />
    <Field label="Email address" type="email" bind:value={form.email} autocomplete="off" hint="It isn't checked. Who has this address can set a new password." />
    <Field label={editing ? 'New password' : 'Password'} type="password" bind:value={form.password} required={!editing} minlength={8} autocomplete="new-password" hint={editing ? 'Empty to keep it. A new one signs the user out.' : 'At least 8 characters.'} />
    <fieldset class="space-y-2">
      <legend class="mb-1 text-sm font-medium">Roles</legend>
      {#each roles as role (role.name)}
        <label class="check"><input type="checkbox" value={role.name} bind:group={form.roles} /><span>{role.name} <span class="text-muted">{role.description}</span></span></label>
      {/each}
    </fieldset>
    <label class="check"><input type="checkbox" bind:checked={form.disabled} /><span>Disabled <span class="text-muted">Ends all connections at once.</span></span></label>
    {#if formError}<Notice>{formError}</Notice>{/if}
    <div class="flex flex-wrap gap-2">
      <button class="btn btn-main" disabled={busy}>Save</button>
      <button type="button" class="btn" onclick={() => dialog.close()}>Cancel</button>
    </div>
  </form>
  {#if editing && editing.id !== session.me!.id}
    {#key editing.id}
      <div class="mt-5 space-y-3 border-t border-line pt-4">
        {#if second.includes(editing.id)}
          <Confirm label="Turn off two-step sign-in" question="Only if you are sure who asks for it." disabled={busy} onyes={() => change(() => web('DELETE', `/admin/second/${editing!.id}`))} />
        {/if}
        <Confirm label="Delete user" question="This can't be undone." disabled={busy} onyes={() => change(() => call('DELETE', `${api}/${editing!.id}`))} />
      </div>
    {/key}
  {/if}
</dialog>
