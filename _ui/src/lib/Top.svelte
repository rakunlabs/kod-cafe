<script lang="ts">
  import { LogOut, Moon, Sun } from '@lucide/svelte';
  import Logo from '@/lib/Logo.svelte';
  import { can, route, session, signOut, switchTheme, theme } from '@/lib/state.svelte';

  const own = [
    { to: '/rooms', label: 'Rooms' },
    { to: '/friends', label: 'Friends' },
    { to: '/account', label: 'Account' },
  ];
  const admin = [
    { to: '/admin/rooms', label: 'Open rooms', needs: 'rooms:write' },
    { to: '/admin/users', label: 'Users', needs: 'users:read' },
    { to: '/admin/providers', label: 'Sign-in', needs: 'providers:write' },
    { to: '/admin/mail', label: 'Mail', needs: 'mail:write' },
  ];
  const mine = $derived(admin.filter((page) => can(page.needs)));
  const inAdmin = $derived(route.path.startsWith('/admin/'));
</script>

{#snippet tab(to: string, label: string, active: boolean, count = 0)}
  <a href={to} aria-current={active ? 'page' : undefined} class="rounded-md px-2.5 py-1 text-sm whitespace-nowrap {active ? 'bg-layer-2 text-text' : 'text-muted hover:bg-hover hover:text-text'}">{label}{#if count}<span class="ml-1.5 rounded bg-accent px-1.5 text-xs font-medium text-white tabular-nums">{count}<span class="sr-only"> want to be your friend</span></span>{/if}</a>
{/snippet}

<header class="border-b border-line bg-deep">
  <div class="mx-auto flex min-h-14 max-w-5xl flex-wrap items-center gap-x-4 gap-y-1 px-5 py-2">
    <a href="/" class="flex items-center gap-2 font-semibold"><Logo />{session.info?.name ?? 'kod.cafe'}</a>
    {#if session.me}
      <nav aria-label="Pages" class="order-last -mx-2.5 flex w-full gap-1 overflow-x-auto sm:order-none sm:mx-0 sm:w-auto">
        {#each own as page (page.to)}{@render tab(page.to, page.label, route.path.startsWith(page.to), page.to === '/friends' ? session.asked : 0)}{/each}
        {#if mine.length}{@render tab(mine[0].to, 'Administration', inAdmin)}{/if}
      </nav>
    {/if}
    <div class="ml-auto flex items-center gap-1">
      {#if session.me}<span class="mr-1 hidden max-w-40 truncate text-sm text-muted sm:block">{session.me.username}</span>{/if}
      <button class="btn btn-quiet btn-small" aria-label={theme.dark ? 'Use light colors' : 'Use dark colors'} onclick={switchTheme}>
        {#if theme.dark}<Sun size={16} />{:else}<Moon size={16} />{/if}
      </button>
      {#if session.me}
        <button class="btn btn-quiet btn-small" aria-label="Sign out" title="Sign out" onclick={signOut}><LogOut size={16} /></button>
      {:else if session.info && route.path !== '/login'}
        <a class="btn btn-small" href="/login">Sign in</a>
      {/if}
    </div>
  </div>
  {#if inAdmin && session.me}
    <nav aria-label="Administration" class="mx-auto flex max-w-5xl gap-1 overflow-x-auto px-2.5 pb-2 sm:px-5">
      {#each mine as page (page.to)}{@render tab(page.to, page.label, route.path === page.to)}{/each}
    </nav>
  {/if}
</header>
