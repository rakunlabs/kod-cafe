<script lang="ts">
  import { call, Problem, said } from '@/lib/api';
  import Brand from '@/lib/Brand.svelte';
  import Field from '@/lib/Field.svelte';
  import Notice from '@/lib/Notice.svelte';
  import Small from '@/lib/Small.svelte';
  import { go, route, safe, session } from '@/lib/state.svelte';

  /** Shows the form for the password also if the page is without it. */
  let { password: asked = false }: { password?: boolean } = $props();

  const query = new URLSearchParams(route.query);
  const info = $derived(session.info!);
  const next = safe(query.get('redirect_path'));
  const provider = $derived(info.providers.find((one) => one.name === query.get('provider'))?.label ?? 'The provider');
  const problems: Record<string, string> = $derived({
    down: `${provider} can't be reached right now. Try again later.`,
    cancelled: `You were not signed in, because it was cancelled at ${provider}.`,
    late: 'This took too long, or was started somewhere else. Try again.',
    busy: 'Too many people are signing in right now. Try again in a few minutes.',
    domain: 'Only some email addresses may sign in here, and yours is none of them.',
    failed: `Signing in with ${provider} didn't work. Try again, or tell the administrator.`,
    no_account: `No account here belongs to yours at ${provider}. If you have one, sign in with your password and connect the two on the page of your account.`,
    disabled: 'Your account is disabled.',
    signed_out: 'You are not signed in any more. Sign in and try again.',
  });

  const form = $derived(info.password === 'shown' || (info.password === 'hidden' && (asked || !info.providers.length)));

  // The first one becomes the administrator.
  let creating = $state(session.info!.first && session.info!.signup === 'open');
  let username = $state('');
  let password = $state('');
  let error = $state('');
  let busy = $state(false);

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    busy = true;
    error = '';
    try {
      const path = creating ? '/login/register/local' : '/login/pass/local' + more;
      const answer = await call<{ next?: string }>('POST', path, { username: username.trim(), password, ...(creating ? { password_confirm: password } : {}) });
      // Who needs a code goes on there.
      if (answer.next) go(answer.next + location.hash);
      else location.assign((next || '/rooms') + location.hash);
    } catch (e) {
      if (e instanceof Problem && e.status === 401) error = 'The username or the password is wrong.';
      else if (e instanceof Problem && e.code === 'too_many_attempts') error = 'Too many wrong passwords. Try again in a while.';
      else if (e instanceof Problem && e.code === 'user_exists') error = 'Somebody else has this name.';
      else error = said(e instanceof Problem ? e.message.replace(/^invalid_input: /, '') : e);
      busy = false;
    }
  }

  const more = $derived(next ? '?next=' + encodeURIComponent(next) : '');
</script>

<Small
  title={creating ? 'Create an account' : 'Sign in'}
  text={info.first && creating ? 'You are the first one here, so this account becomes the administrator.' : next.startsWith('/oauth/') && !creating ? 'kod goes on once you are signed in.' : undefined}
>
  {#if query.get('problem')}<Notice>{problems[query.get('problem')!] ?? problems.failed}</Notice>{/if}

  {#if session.me}
    <Notice kind="ok">You are signed in as {session.me.username}. <a class="link" href="/rooms">Go to your rooms</a></Notice>
  {/if}

  {#if info.providers.length}
    <div class="space-y-2">
      {#each info.providers as one (one.name)}
        <a class="btn w-full" rel="external" href="/login/pass/{one.name}?next={encodeURIComponent(next)}" onclick={(event) => { event.preventDefault(); location.assign(event.currentTarget.href); }}><Brand brand={one.brand} />Continue with {one.label}</a>
      {/each}
    </div>
    {#if form}<div class="flex items-center gap-3 text-[13px] text-muted before:h-px before:flex-1 before:bg-line after:h-px after:flex-1 after:bg-line">or</div>{/if}
  {/if}

  {#if form}
    <form class="space-y-4" onsubmit={submit}>
      <!-- svelte-ignore a11y_autofocus -->
      <Field label="Username" bind:value={username} name="username" required minlength={creating ? 2 : 1} maxlength={64} autocomplete="username" autocapitalize="none" spellcheck="false" autofocus hint={creating ? "Others see it in a room, and it can't change later." : undefined} />
      <Field label="Password" type="password" bind:value={password} name="password" required minlength={creating ? 8 : 1} autocomplete={creating ? 'new-password' : 'current-password'} hint={creating ? 'At least 8 characters.' : undefined} />
      {#if error}<Notice>{error}</Notice>{/if}
      <button class="btn btn-main w-full" disabled={busy}>{creating ? 'Create account' : 'Sign in'}</button>
    </form>

    <div class="flex flex-wrap justify-between gap-x-4 gap-y-1 text-sm">
      {#if info.signup === 'mail'}
        <a class="link" href="/signup{more}">Create an account</a>
      {:else if info.signup === 'open'}
        <button class="link" onclick={() => { creating = !creating; error = ''; }}>{creating ? 'I have an account' : 'Create an account'}</button>
      {:else if !info.providers.length}
        <span class="text-muted">New accounts are not possible here right now.</span>
      {/if}
      {#if info.mail}<a class="link" href="/forgot{more}">Forgot your password?</a>{/if}
    </div>
  {:else if !info.providers.length}
    <p class="text-muted">Nobody can sign in here right now.</p>
  {/if}
</Small>
