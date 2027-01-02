# kod.cafe

Accounts for the rooms of [kod](https://github.com/rakunlabs/kod), a code editor in which several people can work on the same files. This is the server behind `https://kod.cafe`, and anyone can run it.

It signs people in, knows who may enter which room, and signs tickets for that. The messages of the rooms go through [`kod-server`](https://github.com/rakunlabs/kod#the-server), which checks the tickets. Neither of the two can read what is in a room: that key is in the part of an invitation after `#`, which nobody sends to a server.

The two don't need to talk to each other: kod gets a ticket here and shows it to `kod-server`. [How they work together](https://github.com/rakunlabs/kod/blob/main/docs/protocol.md#how-the-relay-and-the-accounts-work-together) has a picture of that and says what happens when one of them is down. The rest of that page is the exact protocol.

## Run it with Docker

`deploy` has all of it for one server: this program, `kod-server`, PostgreSQL, and [Turna](https://github.com/rakunlabs/turna), which gets the certificate. You need Docker with Compose 2.23.1 or newer, a domain that leads to the server, and port 443.

```sh
git clone https://github.com/rakunlabs/kod-cafe && cd kod-cafe/deploy
./setup kod.cafe me@example.com
docker compose up -d
```

`setup` writes new keys and passwords into the folder `config` and `compose.override.yaml`, and prints the password of `admin`. Keep a copy of both: without `ticket_key`, nobody can read the secrets in the database. `config/kod-cafe.yaml` only has the address, the keys and the database. Everything else is set on the pages for administrators.

Then set up mail at `/admin/mail`, and let everybody create an account at `/admin/providers`.

```sh
docker compose pull && docker compose up -d    # Update
./backup                                       # Back up into /var/backups/kod-cafe
```

`backup` keeps 14 days. Run it each day, and copy the files to another computer. They have all keys in them. To restore one, unpack it into an empty folder and run there:

```sh
docker compose up -d --wait database
docker compose exec -T database pg_restore -U postgres -d postgres --clean --if-exists < database.dump
docker compose up -d
```

If Turna runs on the server already, turn the one from here off at the end of `compose.override.yaml` before the first start, choose free ports there, and add the routers and middlewares from `config/turna.yaml` to its configuration.

A tag such as `v0.1.0` makes a release: GitHub builds the images `ghcr.io/rakunlabs/kod-cafe` and `ghcr.io/rakunlabs/kod-server`. The second one comes from the commit of kod in `.github/workflows/release.yml`, and is only built again when that changes.

After an update of `kod-server`, all rooms break for a moment, and kod connects again by itself.

## Run it without Docker

You need Go and [pnpm](https://pnpm.io). Make a key first:

```sh
make build && cp dist/kod-cafe .
./kod-cafe key
```

Put the private one into `kod-cafe.yaml`:

```yaml
external_url: https://kod.cafe
ticket_key: ...          # from `kod-cafe key`
admin:                   # is created when there are no users yet
  username: admin
  password: ...
server:
  host: 127.0.0.1
  port: 8080
store:
  postgres: postgres://user:pass@localhost/kod
```

Without `admin`, the first one who signs up becomes the administrator. Without `store`, the data is in the file `kod-cafe.db`. Each value can also come from a variable, such as `KOD_CAFE_TICKET_KEY`.

Then start both programs, with the public key for `kod-server`:

```sh
./kod-cafe
kod-server --listen 127.0.0.1:4455 --accounts https://kod.cafe --key PUBLIC_KEY
```

A web server with a certificate goes in front of them. `/r/*` and `/.well-known/kod.json` go to `kod-server`, and everything else to this program. [`deploy/setup`](deploy/setup) has the configuration of [Turna](https://github.com/rakunlabs/turna) for that.

If `kod-server` has another address than `external_url`, enter that at `/admin/rooms`, and give it to `kod-server` with `--address`.

Administrators manage users at `/admin/users`.

## Two-step sign-in

People can turn it on at `/account`, with any authenticator app. Then each sign-in needs a code from it, also one through a provider. There are 10 recovery codes for who loses the phone. If those are gone too, an administrator can turn it off at `/admin/users`.

The keys for the apps are encrypted with a key made from `ticket_key`. With a new `ticket_key`, the codes of the apps don't work any more, but the recovery codes do.

## Mail

Administrators set up mail at `/admin/mail`, with an SMTP server or [Nightmail](https://nightmail.dev), also your own installation of it. The page can send a test. Set this up before you let everybody create an account at `/admin/providers`.

With mail turned on:

- Who signs up gets a link first, and chooses a username and a password there. So each new account has an address that works.
- `Forgot your password?` on the sign-in page sends the username and a link. A new password ends all sessions, also those of kod.
- People change their address at `/account`, with their password and a link to the new one.

An address belongs to one account. Without mail, people sign up on the sign-in page without an address, and an administrator has to set a new password for those who forget theirs.

From one internet address, 30 accounts an hour are possible, and one mail address gets at most 5 mails an hour. This is counted in memory, so it starts again with the server. The web server in front has to send `X-Forwarded-For`, and must not take one from outside. The configuration of Turna in `deploy` does that. Otherwise everybody counts as one.

The password of the SMTP server and the key of Nightmail are encrypted like the client secrets below, so enter them again after changing `ticket_key`.

## Friends and who may enter

People ask each other at `/friends`, by username. Who says no is not told to the other one, who also can't ask again and again. Somebody who asks can see from the answer whether a username exists. An account can ask 30 people an hour.

The owner chooses at `/rooms` or in the panel of kod who may enter a room: everybody with the link, everybody with an account, friends, or people on a list. It is the same setting in both places. Who may not enter any more is disconnected at once, if this server knows the [admin key](#open-rooms) of `kod-server`. What guests may do in a room is decided by the kod of the owner, not here.

## Invitations

The owner of a room invites friends in the panel of kod, and the invitation shows up in the kod of the friend. It has the link in it, and with that the key of the room, so kod encrypts it for the computers of the friend. This server only passes it on, and sees who invites whom to which room.

But it also says which computers somebody has. A server that lies could add one of its own. So kod shows a code for each new computer and asks before it sends anything there. Who compares the codes, such as on the phone, doesn't have to believe the server. People see their computers and the codes at `/account`.

With [mail](#mail), who is invited also gets a mail, at most one an hour from each friend. It says who invites, but not to what, as this server doesn't know. People turn it off at `/account`.

An invitation lasts a week. It is gone once the friendship, the room or the access to it ends. Signing out everywhere forgets all computers.

## Open rooms

Administrators see at `/admin/rooms` which rooms are open, whose they are and how much goes through them. They can close a room or remove somebody for an hour. For that, start `kod-server` with a key:

```sh
openssl rand -base64 32 > admin.key
kod-server --admin-key-file admin.key ...
```

and add it on that page, with the address at which this server reaches it, such as `http://127.0.0.1:4455`, and what is in `admin.key`. The addresses that kod uses are there too.

`relays`, `relay_admin` and `signup` can also be in `kod-cafe.yaml`, for the first start. They don't count any more once somebody has saved them on the page.

Then blocking somebody in a room, and disabling or deleting an account, also ends the connections at once. Without it, those last until they break.

## Sign in with Google, GitHub and others

Administrators add providers at `/admin/providers`: Google, GitHub, or any other one with OpenID Connect, such as Keycloak. Make an OAuth client there first, with the callback address `https://kod.cafe/login/callback/NAME`, where `NAME` is the name that you give the provider here.

For each provider you choose whether people without an account can make one, which is separate from accounts with a password, and which email domains may sign in. Newcomers choose a username. Who has an account already signs in to it and connects the provider at `/account`. Accounts are never connected by themselves because the email address is the same.

On the same page, administrators choose whether everybody can create an account with a password, and where people can sign in with one:

- On the sign-in page.
- Only at `/login/password`, while the sign-in page shows the providers.
- Not at all. Then there are also no new accounts with a password, and `Forgot your password?` is off. This needs a provider that is connected to your own account.

The server refuses changes after which no administrator could sign in. If that happens anyway, because the provider is down for example, put `password_login: true` into `kod-cafe.yaml` and start the server again. It brings passwords back until you remove it.

The client secrets are encrypted in the database with a key made from `ticket_key`. With a new `ticket_key`, enter them again.

## Leaving

People download what the server knows about them, and delete their account, at `/account`. That closes their rooms, and everything that belongs to the account goes with it. Backups have it until they are deleted. `/privacy` says what is kept. If you run this for others, look whether it fits what you do, such as how long you keep logs.

## Attacks

What stops somebody who guesses passwords:

- 5 wrong passwords lock the account for 15 minutes, and then for longer, up to an hour. The same goes for wrong codes of the two-step sign-in. Somebody can use this to keep others out on purpose. A provider still lets them in.
- One internet address has 100 tries an hour, over all accounts.
- Two-step sign-in and providers make a guessed password worthless. Administrators should have the first, or turn passwords off.

What stops somebody who wants to keep the server busy:

- Checking a password takes a tenth of a second on purpose. At most half of the processors do that, and at most 50 sign-ins wait. Others are asked to try again, and everything else goes on: kod, rooms, and who is signed in already.
- Turna takes at most 1200 requests a minute from one internet address, and 300 for rooms. `deploy/setup` writes that.
- New accounts and mails have limits, see above.

This doesn't help against many thousands of computers, or against more traffic than the line can take. No program on the server can do that, as the traffic has arrived by then. It has to stop before:

1. The company that runs the server often filters floods of packets by itself. Look there first when nothing answers.
2. A service such as Cloudflare in front hides the address of the server and filters requests. Then the firewall has to let only that service in, the certificate needs DNS or comes from there, and both Turna and its limits have to know which addresses may send `X-Forwarded-For`, or everybody counts as one. It can read what goes through, such as passwords, but not what is in a room.

Signs of an attack are status 429 and 503 in the log, and many lines for `/login/pass/local`. Turning passwords off at `/admin/providers` ends an attack on them at once, as long as your own account has a provider.

## Develop

The pages are written in Svelte and Tailwind, in `_ui`, and become a part of the program. For them you need [pnpm](https://pnpm.io). `make build` builds all of it into `dist/kod-cafe`. While you work on the pages, run `make run` and `make run-ui` in two terminals and open `http://localhost:3000`.

`make test` runs the tests with SQLite. For PostgreSQL, set `KOD_CAFE_TEST_POSTGRES` to the address of a database that may be emptied.

| Folder | |
|---|---|
| `internal/rooms` | Who may enter a room |
| `internal/ticket` | Signs tickets |
| `internal/relays` | Shows and ends what is open at `kod-server` |
| `internal/mail` | Sends mails |
| `internal/limit` | Counts, so that nobody does too much |
| `internal/providers` | Signing in with Google, GitHub and others |
| `internal/seal` | Encrypts secrets and cookies |
| `_ui` | The pages |
| `internal/friends` | Who is a friend of whom |
| `internal/invites` | Invitations between friends, and their computers |
| `internal/server` | The API for kod and for the pages |
| `internal/store` | The database |
| `internal/auth`, `internal/store/auth` | Accounts and sign-in, from the [Auth Kit of ada](https://github.com/rakunlabs/ada/tree/main/_examples/authkit) |
