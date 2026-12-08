# Nitka

A lightweight team wiki on top of git. Pages know which pages they rely on and are
marked "possibly outdated" when those pages change.

## Install

You need a server with Docker and Docker Compose, free ports 80 and 443, and a
domain that points at the server.

```sh
git clone https://github.com/kreicer/nitka.git && cd nitka
cp .env.example .env              # set NITKA_URL=https://wiki.example.com
docker compose up -d
```

Caddy gets a certificate for the domain by itself. The database password is
generated on the first start; you never need it by hand.

Create the admin account with the one-time setup link from the log:

```sh
docker compose logs nitka | grep setup
```

The link changes on every start; use the last one. The admin invites everyone else
in Manage → Users.

To try it on your own machine without a domain, keep `NITKA_URL=http://localhost`
and open <http://localhost>.

## Update

```sh
git pull
docker compose pull
docker compose up -d
```

The database schema is updated on start. To stay on one version, set it in `.env`,
for example `NITKA_VERSION=0.1`. See [releases](https://github.com/kreicer/nitka/releases)
for what changed.

## Backups

Nitka makes a backup every night at 03:00 and keeps the last 7; the schedule and
how many to keep are in Manage → Backups. The time zone is `TZ` in `.env`.

Backups are in the `backups/` folder next to `compose.yaml`. Each backup is one file,
`nitka-DATE-TIME.tar.gz`, with the database, the git history, attachments (unless
they are in an external S3) and the key that encrypts saved tokens. So:

- copy backups off the server (rsync, restic, cloud storage): a backup on the same
  disk does not survive losing the disk;
- keep them like passwords: a backup lets anyone read the whole wiki and the tokens.

Make a backup now:

```sh
docker compose exec nitka nitka backup
```

Restore (replaces the whole wiki):

```sh
docker compose stop nitka
docker compose run --rm nitka restore -force /var/lib/nitka/backups/nitka-20261206-030000.tar.gz
docker compose start nitka
```

To move to another server, install Nitka there as above but do not sign up; put the
archive into `backups/` and run the same three commands (`-force` is not needed
while the wiki has no users).

## Attachments in an external S3

Attachments are stored on the server's disk by default. To move them to S3 (AWS,
MinIO, Yandex Object Storage or any compatible service), use Manage → Storage: Nitka
checks access, copies the files and switches over. Such files are not included in
backups; set up versioning and copies in the S3 itself.

## Pushing to git

In Manage → Git you can set an external repository (GitHub, GitLab, your own
server), and Nitka pushes every change there. It is a spare copy of the history and
a way to read the wiki with ordinary git tools.

## Forgot the admin password

```sh
docker compose exec nitka nitka admin reset-password admin
```

It prints a one-time link that works for 24 hours.

## Development

```sh
make db                       # PostgreSQL and S3 for development (compose.dev.yaml)
make build                    # the UI and bin/nitka
NITKA_DATABASE_URL=postgres://nitka:nitka@localhost:5433/nitka bin/nitka serve
make test
docker build -t ghcr.io/kreicer/nitka:dev .   # image from source; NITKA_VERSION=dev in .env
```

## License

[AGPL-3.0](LICENSE). You may run Nitka for yourself or your company, change it and
share it; if you run a changed Nitka as a service for others, you must publish your
changes.
