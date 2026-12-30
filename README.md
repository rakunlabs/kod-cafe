# kod.cafe

Accounts for the rooms of [kod](https://github.com/rakunlabs/kod), a code editor in which several people can work on the same files. This is the server behind `https://kod.cafe`, and anyone can run it.

It signs people in, knows who may enter which room, and signs tickets for that. The messages of the rooms go through [`kod-server`](https://github.com/rakunlabs/kod#the-server), which checks the tickets. Neither of the two can read what is in a room: that key is in the part of an invitation after `#`, which nobody sends to a server.

The two never talk to each other: kod gets a ticket here and shows it to `kod-server`. [How they work together](https://github.com/rakunlabs/kod/blob/main/docs/protocol.md#how-the-relay-and-the-accounts-work-together) has a picture of that and says what happens when one of them is down. The rest of that page is the exact protocol. *kod itself can't sign in yet.*

## Run it

You need Go. Make a key first:

```sh
go build ./cmd/kod-cafe
./kod-cafe key
```

Put the private one into `kod-cafe.yaml`:

```yaml
external_url: https://kod.cafe
ticket_key: ...          # from `kod-cafe key`
signup: true             # everybody can make an account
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

A web server with a certificate goes in front of them. With [Caddy](https://caddyserver.com):

```
kod.cafe {
    @rooms path /r/* /.well-known/kod.json
    reverse_proxy @rooms 127.0.0.1:4455
    reverse_proxy 127.0.0.1:8080
}
```

If `kod-server` has another address than `external_url`, put that into `relays`, and give it to `kod-server` with `--address`.

Administrators manage users at `/api/admin/users/ui/`.

## Develop

`make test` runs the tests with SQLite. For PostgreSQL, set `KOD_CAFE_TEST_POSTGRES` to the address of a database that may be emptied.

| Folder | |
|---|---|
| `internal/rooms` | Who may enter a room |
| `internal/ticket` | Signs tickets |
| `internal/server` | Web pages and the API for kod |
| `internal/store` | The database |
| `internal/auth`, `internal/store/auth` | Accounts and sign-in, from the [Auth Kit of ada](https://github.com/rakunlabs/ada/tree/main/_examples/authkit) |
