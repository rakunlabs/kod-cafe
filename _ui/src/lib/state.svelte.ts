import { call, Problem, web, type Friends, type Info, type Me } from '@/lib/api';

export const route = $state({ path: location.pathname, query: location.search });

function moved() {
  route.path = location.pathname;
  route.query = location.search;
}
addEventListener('popstate', moved);

export function go(to: string, replace = false) {
  history[replace ? 'replaceState' : 'pushState'](null, '', to);
  moved();
  scrollTo(0, 0);
}

/** Lets links to own pages change the page without loading it again. */
export function onLink(event: MouseEvent) {
  if (event.defaultPrevented || event.button || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
  const link = (event.target as Element).closest('a');
  if (!link || link.target || link.origin !== location.origin || link.hasAttribute('download')) return;
  if (link.pathname === location.pathname && link.hash) return;
  event.preventDefault();
  go(link.pathname + link.search);
}

/** An address on this server to go on at, or nothing. */
export function safe(to: string | null) {
  if (!to?.startsWith('/')) return '';
  const url = new URL(to, location.origin);
  return url.origin === location.origin ? url.pathname + url.search : '';
}

export const session = $state<{ info: Info | null; me: Me | null; error: string; asked: number }>({ info: null, me: null, error: '', asked: 0 });

export async function load() {
  session.error = '';
  try {
    const info = await web<Info>('GET', '/info');
    session.me = info.session ? await who() : null;
    session.info = info;
    // How many want to be a friend, for the tab.
    session.asked = 0;
    if (session.me) web<Friends>('GET', '/friends').then((list) => (session.asked = list.asked.length), () => {});
  } catch (e) {
    session.error = e instanceof Error ? e.message : String(e);
  }
}

async function who() {
  try {
    return await call<Me>('GET', '/api/account');
  } catch (e) {
    if (e instanceof Problem && e.status === 401) return null;
    throw e;
  }
}

export async function signOut() {
  await call('POST', '/logout');
  await load();
  go('/');
}

export const can = (permission: string) =>
  !!session.me?.permissions.some((own) => own === '*' || own === permission || (own.endsWith('*') && permission.startsWith(own.slice(0, -1))));

export const loginFor = (to: string) => '/login?redirect_path=' + encodeURIComponent(to);

export const theme = $state({ dark: document.documentElement.classList.contains('dark') });

export function switchTheme() {
  theme.dark = !theme.dark;
  document.documentElement.classList.toggle('dark', theme.dark);
  try {
    localStorage.setItem('kod.theme', theme.dark ? 'dark' : 'light');
  } catch {
    // Then it only lasts until the page is closed.
  }
}
