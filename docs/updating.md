# Updating penciled

[Back up](backup.md) first: you need that backup if you want to go
back. With Docker and v0.3.4 or earlier, stop it
[with more time](#if-you-installed-v034-or-earlier) for that backup. The data folder carries over: a new version updates the database by itself
on start, and never changes your settings files.

If you press **Retry** beside an email that v0.3.4 or earlier had queued, the
customer can get it again, because those versions did not note who already had it.

## The program

Download and check the new archive as in
[Install](install.md#option-a-download-the-program), stop penciled, unpack the new
`penciled` over the old one and start it again. With systemd, `install` it to
`/usr/local/bin/penciled` again and run `systemctl restart penciled`.

## Docker

In the `penciled` folder, ask GitHub which release is the latest, and switch to
that one.

If you used to update with `git pull`, your copy may be newer than the latest
release. Check before switching so you never start an older version on
updated data.

```sh
git fetch --tags
release=$(curl -fsSL -o /dev/null -w '%{url_effective}' https://github.com/Lipford-Dutch/penciled/releases/latest | sed -n 's|^.*/releases/tag/\(v[0-9][0-9.]*\)$|\1|p') && printf '%s\n' "$release"
git rev-list --count "refs/tags/$release..HEAD"
```

The second line prints the release name. If it prints nothing, check your
connection and try again. Stop if any command reports an error.

- **0**: go ahead with the update.
- **Any higher number**: your copy has changes the release does not include,
  so wait for the next release.

Continue in the same terminal so Git uses the release you just checked.

```sh
git checkout "$release"
```

Then build the new version and start it in place of the old one:

```console
$ docker compose up -d --build
```

If you downloaded the ZIP, download the new one, unpack it, and copy your
`.env` and `compose.override.yml` files into it if you made them. Rename the old folder, for example to
`penciled-old`, and give the new one the old name and place. Then run
`docker compose up -d --build` in it. With another folder name, Docker starts
with an empty data folder. Keep the old folder until the new one runs.

## If you installed v0.3.4 or earlier

When penciled stops, it finishes the email it is sending. With a slow mail
server that can take up to 45 seconds. The files that came with v0.3.4 and
earlier allow only 10 seconds with Docker and 20 with systemd. After that the
email is cut off, and the customer can get it a second time.

That is also true for the backup you make before the update: where
[Backup and restore](backup.md#back-up-docker) says `docker compose stop`, use
`docker compose stop -t 60` this time.

**Docker.** `git checkout`, or a new ZIP, brings the new `compose.yaml`. If you
use a file of your own, add this line under `penciled:`, beside `restart:`

```yaml
    stop_grace_period: 60s
```

The old container still has the old time. For this one update, stop it by hand,
with these three commands in place of `docker compose up -d --build`:

```console
$ docker compose build
$ docker compose stop -t 60
$ docker compose up -d
```

**With systemd.** The unit file is yours and an update does not change it. In
`/etc/systemd/system/penciled.service`, set `TimeoutStopSec=60s`. Then, as root:

```console
# systemctl daemon-reload
```

Do this before you restart penciled for the update.

## Going back to an older version

Never start an older version on updated data. It may open without an error, but
it does not know what the newer version changed. Put back the backup you made
before the update **before** you start the older version.

Appointments made since that backup are not in it, so write down the new ones
first.

**The program.** Stop penciled. Download the older version's archive from
[Releases](https://github.com/Lipford-Dutch/penciled/releases), check it as in
[Install](install.md#option-a-download-the-program), and unpack its `penciled` over the newer one. With systemd,
stop it with `systemctl stop penciled` and `install` the older program to
`/usr/local/bin/penciled`. Do not start it yet: follow [Restore](backup.md#restore) with
the backup from before the update.

**Docker.** In the `penciled` folder, with the version you had:

```console
$ docker compose stop
$ git checkout v0.3.4
$ docker compose build
```

Then follow [Restore](backup.md#restore) from step 2, with the backup from before the
update. Without Git, use the folder you kept from the older version, under the
old name, and run the same `stop` and `build` in it.

v0.2.0 and earlier cannot pause sending. Leave out the `outbound pause` command
there; penciled then sends from the moment it starts.

## Updating from v0.1.0

The port penciled listens on changed from 8080 to 3003. Point your reverse proxy or tunnel at the new one,
or keep the old one with `addr = "127.0.0.1:8080"` under `[server]` in
`config.toml` (systemd: `PENCILED_ADDR`; Docker: `PENCILED_PORT=8080`). Copy
the new `penciled.service` too, since it sets the port.
