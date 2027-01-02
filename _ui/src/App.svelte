<script lang="ts">
  import type { Component } from 'svelte';
  import Small from '@/lib/Small.svelte';
  import Top from '@/lib/Top.svelte';
  import { can, go, load, loginFor, onLink, route, session } from '@/lib/state.svelte';
  import Account from '@/pages/Account.svelte';
  import Ask from '@/pages/Ask.svelte';
  import Authorize from '@/pages/Authorize.svelte';
  import Code from '@/pages/Code.svelte';
  import Email from '@/pages/Email.svelte';
  import Friends from '@/pages/Friends.svelte';
  import Home from '@/pages/Home.svelte';
  import Login from '@/pages/Login.svelte';
  import Password from '@/pages/Password.svelte';
  import Privacy from '@/pages/Privacy.svelte';
  import Rooms from '@/pages/Rooms.svelte';
  import Welcome from '@/pages/Welcome.svelte';
  import Mail from '@/pages/admin/Mail.svelte';
  import OpenRooms from '@/pages/admin/OpenRooms.svelte';
  import Providers from '@/pages/admin/Providers.svelte';
  import Users from '@/pages/admin/Users.svelte';

  /** `bare` pages are one step with nothing around it. `needs` is a permission, or '' for an account. */
  type Shown = { page: Component<any>; bare?: boolean; needs?: string; props?: object };
  const pages: Record<string, Shown> = {
    '/': { page: Home },
    '/login': { page: Login, bare: true },
    '/login/password': { page: Login, bare: true, props: { password: true } },
    '/login/code': { page: Code, bare: true },
    '/signup': { page: Ask, bare: true, props: { what: 'signup' } },
    '/signup/confirm': { page: Password, bare: true, props: { what: 'signup' } },
    '/forgot': { page: Ask, bare: true, props: { what: 'forgot' } },
    '/reset': { page: Password, bare: true, props: { what: 'reset' } },
    '/welcome': { page: Welcome, bare: true },
    '/authorize': { page: Authorize, bare: true, needs: '' },
    '/account/email': { page: Email, bare: true, needs: '' },
    '/rooms': { page: Rooms, needs: '' },
    '/privacy': { page: Privacy },
    '/friends': { page: Friends, needs: '' },
    '/account': { page: Account, needs: '' },
    '/admin/rooms': { page: OpenRooms, needs: 'rooms:write' },
    '/admin/users': { page: Users, needs: 'users:read' },
    '/admin/providers': { page: Providers, needs: 'providers:write' },
    '/admin/mail': { page: Mail, needs: 'mail:write' },
  };

  load();
  const path = $derived(route.path.replace(/(.)\/+$/, '$1'));
  const shown = $derived(pages[path]);
  const mustSignIn = $derived(!!session.info && shown?.needs !== undefined && !session.me);

  $effect(() => {
    // What is behind # is the secret of a link, and has to survive.
    if (mustSignIn) go(loginFor(route.path + route.query) + location.hash, true);
  });
</script>

<svelte:document onclick={onLink} />

{#if session.error}
  <Small title="The server doesn't answer" text={session.error}>
    <button class="btn btn-main" onclick={load}>Try again</button>
  </Small>
{:else if !session.info && path !== '/'}
  <p class="sr-only" role="status">Loading</p>
{:else}
  {#if !shown?.bare}<Top />{/if}
  {#if !shown}
    <Small title="There is no such page" text="The address may be wrong, or the page is gone."><a class="btn" href="/">To the start</a></Small>
  {:else if mustSignIn}
    <p class="sr-only" role="status">Loading</p>
  {:else if shown.needs && !can(shown.needs)}
    <Small title="Only for administrators" text="Your account may not see this page."><a class="btn" href="/rooms">Your rooms</a></Small>
  {:else}
    {#key path}<shown.page {...shown.props} />{/key}
  {/if}
{/if}
