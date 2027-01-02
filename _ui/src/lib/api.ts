/** What the server has said is wrong. `message` is for people. */
export class Problem extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message);
  }
}

export async function call<T = void>(method: string, path: string, body?: unknown): Promise<T> {
  let answer: Response;
  try {
    answer = await fetch(path, {
      method,
      headers: { Accept: 'application/json', ...(body === undefined ? {} : { 'Content-Type': 'application/json' }) },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    throw new Problem(0, 'offline', "The server can't be reached. Check your connection and try again.");
  }
  const text = await answer.text();
  let data: any = {};
  try {
    data = text ? JSON.parse(text) : {};
  } catch {
    // Such as the page of a proxy.
  }
  if (!answer.ok) {
    throw new Problem(answer.status, data.error ?? '', data.message ?? data.error ?? `The server answered with ${answer.status}.`);
  }
  return data as T;
}

export const web = <T = void>(method: string, path: string, body?: unknown) => call<T>(method, '/api/web' + path, body);

/** What to show. Some messages of the server are no whole sentences. */
export function said(e: unknown) {
  const text = e instanceof Error ? e.message : String(e);
  return text.charAt(0).toUpperCase() + text.slice(1) + (/[.!?]$/.test(text) ? '' : '.');
}

export type Connection = { name: string; label: string; brand: string; account: string; connected: boolean };
export type Info = {
  name: string;
  version: string;
  signup: '' | 'open' | 'mail';
  /** Hidden is only at /login/password. */
  password: 'shown' | 'hidden' | 'off';
  first: boolean;
  mail: boolean;
  providers: Connection[];
  session: boolean;
};
export type Me = {
  id: string;
  username: string;
  name?: string;
  email?: string;
  roles: string[];
  permissions: string[];
  has_password: boolean;
};
export type Access = 'anyone' | 'accounts' | 'friends' | 'chosen';
export type Account = { id: string; name: string };
export type OpenRoom = {
  room: string;
  owner: Account | null;
  since: number;
  bytes: number;
  guests: { account: Account | null; since: number }[];
};
export type Room = { id: string; name: string; access: Access; created: number; open: OpenRoom | null };
export type Person = { id: string; username: string; name: string };
export type Invitation = { from: Person; room: string; created: number };
export type Friends = { friends: Person[]; asked: Person[]; waiting: Person[] };
