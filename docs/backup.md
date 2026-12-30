# Backup and restore

A backup is a copy of everything penciled keeps: your settings, your services
and your appointments. Make one before each update.

## What is in a backup

Everything is in the data folder:

| In the data folder | What it is |
|---|---|
| `config.toml` | Business, service area, calendars and mail settings |
| `types/*.toml` | One file per event type |
| `brand/` | Your logo, once you upload one |
| `secrets/` | Owner password hash, mail password, Google keys (readable only by penciled) |
| `penciled.db` | Bookings, and a copy of calendar busy time (with `-wal` and `-shm` beside it while running) |
| `server.lock` | Empty. Keeps a second server off the folder; a backup does not need it |

Keep a copy somewhere else, such as another computer or a USB drive. It
holds your customers' names, phone numbers and addresses, and your passwords: store it as
carefully as the server. The commands below make a backup that only you can
read.

## Back up the program

This works while penciled runs. It uses the `sqlite3` tool, because copying
`penciled.db` while it is in use can catch it half-written. macOS has the tool;
on Debian and Ubuntu, `apt install sqlite3`.

In the folder that holds `data`:

```console
$ b=backups/$(date +%Y-%m-%d-%H%M%S)
$ (umask 077 && mkdir -p backups && mkdir "$b" && sqlite3 data/penciled.db ".backup $b/penciled.db" && cp -Rp data/config.toml data/types data/secrets "$b"/ && { [ ! -d data/brand ] || cp -Rp data/brand "$b"/; }) && ls "$b"
brand
config.toml
penciled.db
secrets
types
```

**With systemd**, the data is in `/var/lib/penciled`. As root:

```console
# b=/var/backups/penciled/$(date +%Y-%m-%d-%H%M%S)
# (umask 077 && mkdir -p /var/backups/penciled && mkdir "$b" && cd /var/lib/penciled && sqlite3 penciled.db ".backup $b/penciled.db" && cp -Rp config.toml types secrets "$b"/ && { [ ! -d brand ] || cp -Rp brand "$b"/; }) && ls "$b"
brand
config.toml
penciled.db
secrets
types
```

`brand` is there only if you have uploaded a logo. If you see an error, or no
list of files, there is no complete backup: put right what it says and run it
again. Each backup gets a new folder, named for the day and time.

## Back up Docker

In the `penciled` folder. This stops penciled for a few seconds, copies its data
into one file, and starts it again:

```console
$ (umask 077 && mkdir -p ~/penciled-backups)
$ b=~/penciled-backups/penciled-$(date +%Y-%m-%d-%H%M%S).tar
$ docker compose stop
$ (umask 077 && docker cp "$(docker compose ps -aq penciled)":/data - > "$b")
$ docker compose start
$ tar -tf "$b"
data/
data/config.toml
data/penciled.db
...
```

The last command lists what is in the backup. If `data/penciled.db` is not in
the list, the backup is not complete: make it again.

## Restore

A restore sets the data you have now aside, and puts the backup in its place
with sending paused. You then [check it](#check-the-restored-copy). Nothing is
deleted until you delete it yourself.

Appointments made, moved or cancelled after the backup are not in it.

Use your own backup's name in place of the one shown. If a command reports an
error, stop, and [go back to the data you had](#if-something-is-wrong).

On a new computer, install penciled and start it once, then do the same.

**The program.** Stop penciled with Ctrl-C. Then, in the folder that holds
`data`:

```console
$ old=data-before-$(date +%Y-%m-%d-%H%M%S)
$ mv data "$old" && cp -Rp backups/2026-12-03-090000 data
$ ./penciled outbound pause --reason "restored a backup"
$ ./penciled serve
penciled: outbound delivery is paused (restored a backup); resume it from the admin dashboard or run 'penciled outbound resume'
penciled: listening on http://127.0.0.1:3003
```

**With systemd**, as root. `chown` gives the restored files back to the
`penciled` user:

```console
# systemctl stop penciled
# old=/var/lib/penciled-before-$(date +%Y-%m-%d-%H%M%S)
# mv /var/lib/penciled "$old" && cp -Rp /var/backups/penciled/2026-12-03-090000 /var/lib/penciled && chown -R penciled:penciled /var/lib/penciled
# runuser -u penciled -- env PENCILED_DATA=/var/lib/penciled penciled outbound pause --reason "restored a backup"
# systemctl start penciled
```

**With Docker**, the backup goes into a new volume, and the old volume stays as
it is. In the `penciled` folder:

1. Stop penciled:

    ```console
    $ docker compose stop
    ```

2. Make a file named `compose.override.yml` with these lines, and today's date
   in the name. If you have the file from an earlier restore, change the name in
   it to one you have not used:

    ```yaml
    volumes:
      penciled-data:
        name: penciled-data-2026-12-03
    ```

3. Copy the backup into the new volume, pause sending and start:

    ```console
    $ docker compose create
    $ docker cp -a - "$(docker compose ps -aq penciled)":/ < ~/penciled-backups/penciled-2026-12-03-090000.tar
    $ docker compose run --rm penciled outbound pause --reason "restored a backup"
    $ docker compose up -d
    ```

Keep `compose.override.yml`. Without it, penciled goes back to the old volume.
Docker may warn that the old volume "does not match the compose file" and "is
left untouched". That is what you want for now.

## Check the restored copy

1. Open the admin and sign in with the password you had when the backup was
   made. A banner says **Outbound delivery is paused**.
2. Open **Appointments**. The ones you had when the backup was made are there.
3. Open **Calendars & email → Calendars**. Each calendar says **Synced**.
4. Open your booking page and choose a service. It offers times.
5. Press **Resume sending** in the banner, and again on the next page. Then make
   a test booking with your own email address. The email arrives and the
   appointment is on your calendar. Cancel it.

If all of that is right, the restore has worked. Keep the old data until you are
sure you need nothing from it, then delete it: the folder whose name has
`-before-` in it, or with Docker the old volume. `docker volume ls` lists them,
and the first one is called `penciled_penciled-data`:

```console
$ docker volume rm penciled_penciled-data
```

## If something is wrong

Go back to the data you had before the restore. If you were going back to an
older version, install the newer one again first, because that data has been
updated. Stop penciled, then:

- the program or systemd: rename the restored folder, for example to
  `data-restored`, give the `-before-` folder its old name (`data`, or
  `/var/lib/penciled`), and start penciled;
- Docker: rename `compose.override.yml` to `compose.override.yml.off`, or if you
  had one before, put the earlier name back in it. Then run
  `docker compose up -d`.

## Why sending is paused after a restore

Two copies of penciled that both send could email your customers twice.
penciled records a stable instance ID and the last-acknowledged `base_url`
origin in `penciled.db`.

- **Restored to a different address** (for example, copying a production
  database to a staging or test URL): when `penciled serve` starts, it
  detects that `base_url` changed and automatically pauses outbound delivery
  (Google Calendar and CalDAV writes, webhooks and outgoing emails) before
  sending anything. Only `serve` checks this; other commands only read it.
- **Loopback addresses never count**: the built-in default
  `http://127.0.0.1:3003`, `localhost` and the desktop app's address are
  never recorded, so setting your real public address on a fresh install
  does not pause anything. Once a real address is recorded, starting on a
  loopback one (a production folder copied onto a laptop) does pause.
- **Restored to the same address**: because the backup carries the same
  `base_url`, pause explicitly with `penciled outbound pause` before
  starting, or start with `penciled serve --restore` / `PENCILED_RESTORE=1`.
- **While paused**: calendar reads, slot checks, and the public and admin
  pages keep working normally. Any new or retrying calendar write-backs, webhooks and
  emails stay queued in `penciled.db` so nothing is lost, and `/admin`
  shows a warning banner on every page.
- **Resuming**: inspect the status with `penciled outbound status`, or
  the banner in `/admin`. Once you are sure this instance should send live
  calendar updates, webhooks and emails, choose **Resume sending** in the
  admin and confirm, or run `penciled outbound resume` with the server's own
  environment (`PENCILED_BASE_URL` included), and remove `PENCILED_RESTORE=1`
  if you set it. That acknowledges the current `base_url` and lets queued jobs
  deliver on the next worker tick. Webhook delivery requires `serve`.
