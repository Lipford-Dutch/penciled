# Installing penciled

This guide takes you from nothing to a booking page your customers can use.
It is written for the owner of a service business, or the friend who helps
them with computers. You can try penciled in the desktop app without a
terminal. To run a server yourself, you will type a few commands.

## Desktop app

Choose your download on the [Releases page](https://github.com/Lipford-Dutch/penciled/releases/latest).
These are the filenames for v0.3.3.

| Computer | Download | Install |
|---|---|---|
| Windows, x64 | `Penciled-v0.3.3-Windows-x64-setup.exe` | Run the installer. |
| Mac with Apple silicon | `Penciled-v0.3.3-macOS-arm64-signed.dmg` | Open the disk image and drag Penciled to Applications. |
| Linux, x86-64 (Debian or Ubuntu) | `Penciled-v0.3.3-Linux-amd64.deb` | Open the package in your software installer. |
| Linux, x86-64 (AppImage) | `Penciled-v0.3.3-Linux-x86_64.AppImage` | Allow the file to run as a program, then open it. |

The desktop app includes the server. On first launch, it opens the local
workspace with the setup code filled in. Choose how you meet customers,
set your owner password and enter your business details. The app keeps
the data on this computer and chooses its own local port.

The local booking page is only on this computer by default. Quitting
Penciled stops the local server. If you already run a server elsewhere,
choose **Workspace → Switch Server / Workspace…** and add its HTTPS
address. Switching servers leaves your local appointments on this computer.

[Desktop app](DESKTOP.md) has the rest: using it with a server, backing up and
updating.

### Coming in the next version: checking the installer

From the release after v0.3.3, the installers come with a file of their own,
`Penciled-<version>-desktop-checksums.txt`, so you can check that a download
is complete and unchanged. In the folder with both files, on Linux:

```console
$ sha256sum -c Penciled-<version>-desktop-checksums.txt --ignore-missing
```

On a Mac, use `shasum -a 256 -c` in place of `sha256sum -c`. On Windows, run
`Get-FileHash <installer>` in PowerShell and compare the result with the
installer's line in the file.

## Running a standalone server

For a public booking page that stays available when you quit the app,
follow the rest of this guide on a computer that stays on.

Part 1 does everything in the browser after penciled is running. Part 2 does
the same setup by editing files and running commands, for people who prefer
that.

## What you need

- A computer that stays on: a small Linux server, a home server, a Mac mini,
  or a cheap virtual server from any hosting company. Linux and macOS on
  Intel or ARM (Apple silicon, Raspberry Pi 4 and newer with a 64-bit
  system) are supported. The Windows download is the desktop app.
- About 50 MB of disk and 50 MB of memory for the standalone server.
- For mail to your customers: your own mailbox's SMTP settings (any provider
  that lets you send with an app password works).
- For customers to book from anywhere: an address on the internet. Part 1
  step 9 shows two free ways.

penciled needs no account anywhere and no paid service. It stores
everything in one folder, the **data folder**.

# Part 1: install and set up in the browser

## 1. Install

Pick one of the two ways.

### Option A: download the program

1. On the project's GitHub page, open **Releases** and download two files
   from the newest release: the archive for your computer, and
   `checksums.txt`.

   | Computer | Archive |
   |---|---|
   | Linux, Intel or AMD | `penciled_<version>_linux_amd64.tar.gz` |
   | Linux, ARM (Raspberry Pi, ARM servers) | `penciled_<version>_linux_arm64.tar.gz` |
   | Mac with Apple silicon (M1 and newer) | `penciled_<version>_darwin_arm64.tar.gz` |
   | Mac with an Intel processor | `penciled_<version>_darwin_amd64.tar.gz` |

2. Put both in a new folder, say `~/penciled`, open a terminal there, and
   check that the download is complete and unchanged. This example is
   release `v0.0.0-walk` on Linux; use the names of the files you downloaded:

   ```console
   $ sha256sum -c checksums.txt --ignore-missing
   penciled_v0.0.0-walk_linux_amd64.tar.gz: OK
   ```

   On a Mac, use `shasum -a 256 -c checksums.txt --ignore-missing`.

3. Unpack it and check it runs:

   ```console
   $ tar -xzf penciled_v0.0.0-walk_linux_amd64.tar.gz
   $ ls
   LICENSE
   README.md
   THIRD_PARTY_NOTICES.md
   checksums.txt
   penciled
   penciled.service
   penciled_v0.0.0-walk_linux_amd64.tar.gz
   $ ./penciled version
   penciled v0.0.0-walk
   ```

   On a Mac, if the system says penciled cannot be opened because the
   developer cannot be verified, allow it under *System Settings → Privacy &
   Security* and run it again.

### Option B: Docker

If the computer already runs Docker, get the source of the latest release
and start it from there. The first command asks GitHub which release is the
latest and fetches that one into a new folder named `penciled`:

```console
$ git clone --branch "$(curl -fsSL -o /dev/null -w '%{url_effective}' https://github.com/Lipford-Dutch/penciled/releases/latest | sed -n 's|^.*/releases/tag/\(v[0-9][0-9.]*\)$|\1|p')" https://github.com/Lipford-Dutch/penciled.git
$ cd penciled
```

Git then says a few lines about a "detached HEAD". That is expected: the
folder holds one release, not work in progress.

Without Git, download **Source code (zip)** from the
[latest release](https://github.com/Lipford-Dutch/penciled/releases/latest),
unpack it and rename the folder to `penciled`. Docker names your data after
this folder, so keep the name the same when you update.

In that folder:

```console
$ docker compose up -d
$ docker compose ps --format '{{.Name}} {{.Status}}'
penciled-penciled-1 Up 5 seconds (healthy)
```

If another program already uses port 3003, make the `.env` file described
below with `PENCILED_PORT` and `PENCILED_BASE_URL` in it first.

The first run builds the image, which takes a minute. The data folder is a
Docker volume, mounted at `/data`. Docker puts the source folder's name in
front of the container's and the volume's names: in a folder named
`penciled` the volume is `penciled_penciled-data`. The image has no
shell; it runs as an ordinary user (uid 65532), not root, and checks its own
health every 30 seconds.

`compose.yaml` publishes penciled only to the computer itself, at
`http://127.0.0.1:3003`. Step 9 makes it public. The settings you can give
it as environment variables are in a file named `.env` next to
`compose.yaml`, one per line. You make this file yourself; without it the
defaults apply. After changing it, run `docker compose up -d` again:

| Variable | What it does |
|---|---|
| `PENCILED_BASE_URL` | The public address of your booking pages, for example `https://book.example.com`. Wins over the one set in the admin. |
| `PENCILED_SETUP_CODE` | Your own code for the first-run setup page, in place of the one penciled makes and prints in its log. See step 9. |
| `PENCILED_PORT` | The port on this computer, `3003` unless you set it. If you do, and have no public address yet, also set `PENCILED_BASE_URL` to `http://localhost:` and the port. |
| `PENCILED_ADDR` | Where penciled listens. The image sets `0.0.0.0:3003`; leave it. |
| `PENCILED_DATA` | The data folder. The image sets `/data`; leave it. |
| `PENCILED_RESTORE` | Set to `1` when starting from a restored backup at the same address to pause webhooks, outgoing emails and Google Calendar writes until you run `penciled outbound resume`. Remove it afterward. |

To use a folder on the computer in place of the volume, make the folder
first (if Docker makes it, it belongs to root and penciled cannot write to
it), mount it at `/data` and run the container as the folder's owner, for
example
`mkdir -p data && docker run -d --user "$(id -u):$(id -g)" -v "$PWD/data:/data" -p 127.0.0.1:3003:3003 penciled:local`.

Every command in this guide works in the container: put
`docker compose exec penciled /penciled` in front of it. Before you finish
setup (step 3) there is no service yet, so `check` counts 0 event types:

```console
$ docker compose exec penciled /penciled check
ok (0 event types)
mail: not configured
```

`admin password` cannot hide what you type in a container, so it reads the
password only from a pipe:
`printf '%s\n' 'your password' | docker compose exec -T penciled /penciled admin password`.

### Running it all the time (Linux with systemd)

For Option A on a Linux server, the `penciled.service` file that came in the
Linux archive (`deploy/penciled.service` in the source) runs penciled in
the background, starts it at boot and restarts it if it stops. Its first
lines say how to install it. Run the commands below in the folder you
unpacked the archive in. It keeps the data folder in
`/var/lib/penciled`, runs as a user named `penciled` that can write nowhere
else, and listens on `127.0.0.1:3003`. As root:

```console
# useradd --system --home-dir /var/lib/penciled --shell /usr/sbin/nologin penciled
# install -m 755 penciled /usr/local/bin/penciled
# install -m 644 penciled.service /etc/systemd/system/penciled.service
# systemctl daemon-reload
# systemctl enable --now penciled
# journalctl -u penciled --no-pager
penciled: no config.toml in /var/lib/penciled; wrote a starter one (finish setup at /admin/setup)
penciled: listening on http://127.0.0.1:3003
penciled: admin setup is open at /admin/setup; setup code: k3td-9xwq-4hmn-p7ra
```

Run other commands as the `penciled` user, on its data folder:

```console
# runuser -u penciled -- env PENCILED_DATA=/var/lib/penciled penciled check
ok (2 event types)
calendar ics:work: ok, synced under a minute ago
mail: ok (no authentication)
```

Environment variables (`PENCILED_BASE_URL`, `PENCILED_SETUP_CODE`) go in an
override made with `systemctl edit penciled`; the unit file shows an example.

## 2. Start it

With Option A, in the folder where you unpacked it:

```console
$ ./penciled serve
penciled: no config.toml in ./data; wrote a starter one (finish setup at /admin/setup)
penciled: listening on http://127.0.0.1:3003
penciled: admin setup is open at /admin/setup; setup code: k3td-9xwq-4hmn-p7ra
```

It makes the data folder `./data` next to it and keeps running until you
press Ctrl-C. Docker and systemd start it for you.

## 3. First-run setup

Open <http://127.0.0.1:3003/admin> in a browser on the same computer (with
your own port in place of 3003 if you set `PENCILED_PORT`). The first time,
it goes to the setup page, which asks:

1. **How do you meet customers?** *I meet them* (video, phone or my office),
   *I go to them*, or *Both*. With *I meet them* the admin leaves out the
   service area, travel and crews; you can change this later under
   **Settings → Business**.
2. **Setup code**: the code on the line about `/admin/setup` that penciled
   printed when it started (`setup code: k3td-9xwq-4hmn-p7ra` above; yours is
   different and changes each start, so if the log has several, use the last
   one). With Docker read it with `docker compose logs`, with
   systemd with `journalctl -u penciled`. It proves you are the one who
   installed it.
3. **Owner password**: at least 12 characters. It is how you sign in to the
   admin.
4. **Business details**: the name customers see, your time zone, and whether
   to close on US national holidays.

penciled creates your first service from the first answer: a 30-minute
**Intro call** on weekdays from 09:00 to 17:00, or, if you go to your
customers, an **Estimate visit** with two-hour arrival windows.

Press **Finish setup**. You are signed in and see the dashboard, with a
checklist of what to do before you share your booking link. The setup
page is closed for good; from now on `/admin` asks for the password.

The admin works on a phone as well as on a computer. Your public booking
page is the address shown on the dashboard, `http://127.0.0.1:3003` for now.

## 4. Make a service of each kind

A service is one thing customers can book. Open **Services → New service**.

- **A meeting at an exact time** (a phone call, a video meeting, an
  appointment at your office): choose *Exact start times*, set the
  *Appointment length* (30 minutes), *Spacing between start times* (30
  minutes), *Buffer after* (10 minutes) and your *Weekly hours*. Under *How
  you meet*, tick each way it can happen, such as *We call you*.
- **A visit with arrival windows** ("we will arrive between 8:00 and
  10:00"), if you go to your customers: for *Scheduling style* choose
  *Arrival windows*, set the *Appointment length* (1 hour), tick *At your
  address* under *How you meet*, add windows with *Appointments per window*
  (8:00 to 10:00, 2), and fill in *Weekly hours*. Set *Fallback travel time*
  (30 minutes): the time kept free between two visits when penciled cannot tell how far
  apart they are.

Each length is a number and a unit: minutes, hours or days.

Both kinds have *Minimum notice* (how soon a customer can book) and *How far
ahead (days)*. Save, then open your booking page: each service has its own
link, like `http://127.0.0.1:3003/intro-call`.

## 5. Set the service area

For visits, open **Settings → Business** (the service area is hidden there if you answered *I meet them*; switch the mode to *I go to them* or *Both* first):

- **Served postal codes or prefixes**: whole codes or the start of codes. `321`
  covers every code starting 321. Leave it empty to go anywhere.
- **Outside-area message**: what a customer outside it
  reads, for example "We do not travel to that area yet. Call us on 555
  0142."
- **Zones** and **Travel table** (optional): group codes into zones, such as
  north `3210` and south `3211`, and say how many minutes it takes to drive
  between them (45). penciled then keeps that time free between jobs in
  different zones. Nothing is looked up on a map; the minutes are yours.

A customer types their postal code first and sees times only if you go
there. [service-business.md](service-business.md) explains how travel time
decides which windows are offered.

## 6. Connect Google Calendar

penciled can read your busy time from Google Calendar and put each booking
on it. You create a free sign-in key (an "OAuth client") in your own Google
account once; it takes about ten minutes.
[google-calendar.md](google-calendar.md) walks through it.

In short: with a public `https` address (step 9), create a **Web
application** client, paste its ID and secret into **Calendars & email → Calendars**, press
**Connect Google Calendar** and choose your calendars. Without one, use the
command `penciled connect google` on a computer with a browser.

## 7. Add a calendar feed (ICS)

Any calendar that publishes a feed address can block times: open
**Calendars & email → Calendars**, give the feed a short name (`work`) and paste its address.
penciled reads it now and every 15 minutes after.

- **HEY Calendar**: HEY offers a feed per calendar ("Get an ICS feed" in the
  calendar's sharing options). penciled reads your busy time from it but
  cannot write to HEY; you get each booking as a mailed invite (step 8).
- **Apple iCloud, Fastmail, Nextcloud and other CalDAV calendars**: connect
  them with an app-specific password instead, and penciled can also write
  bookings into them. See [caldav.md](caldav.md). A read-only feed works too:
  in Apple's Calendar app, share the calendar as a *Public Calendar* and copy
  its `webcal://` address. Anyone with that address can see the calendar, so
  treat it like a password.
- **Outlook and others**: use the calendar's "publish" or "ICS" address.

Until a calendar has been read once, penciled offers no times at all rather
than times that might be taken. If a feed fails later, penciled keeps the
busy time it last read.

## 8. Mail through your own mailbox

Open **Calendars & email → Email** and enter your mailbox's outgoing (SMTP) settings: *SMTP
host*, *Port* and *Security* (*STARTTLS (port 587)* or *TLS (port 465)*, as
your provider says), *Username*, *Password or app password* and the *From
address*. Most providers want an **app password** here, made in your
mailbox's security settings, not your normal password. Save, then press
**Send test message**; it goes to the owner address.

From then on every booking, change and cancellation mails the customer and
you, with an invite your calendar app can add. Customers' mail has links to
cancel or move the booking.

## 9. Put it on the internet

So far only your own computer can open the booking page. To let customers
in, give penciled a public `https` address. Two free ways:

- **A reverse proxy** on a server with a public IP address and a domain
  name pointing at it. [Caddy](https://caddyserver.com) gets the certificate
  for you. Its whole configuration (`Caddyfile`) is:

  ```
  book.example.com {
  	reverse_proxy 127.0.0.1:3003
  }
  ```

- **A Cloudflare Tunnel**, for a computer at home or the office with no
  public IP address. Cloudflare's free plan carries the traffic from your
  domain to penciled without opening a port on your router. Install
  `cloudflared`, create a tunnel and point a public hostname at
  `http://localhost:3003`, following Cloudflare's guide at
  <https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/>.

Then tell penciled its public address, so links in mail and the Google
sign-in use it: set **Public booking address** under **Settings → Business**
(`base_url` in `config.toml`), or set `PENCILED_BASE_URL` (Docker, systemd).

**If the address is public before you finish setup**, a stranger may find
`/admin/setup` first. They cannot use it: the page asks for the setup code,
which penciled prints only in its own log (step 3). To choose the code
yourself instead, set `PENCILED_SETUP_CODE` before starting penciled. With
Docker, add a line to `.env`:

```console
$ printf 'PENCILED_SETUP_CODE=walk-setup-code-123456\n' >> .env
$ docker compose up -d
$ docker compose logs --no-log-prefix
penciled: no config.toml in /data; wrote a starter one (finish setup at /admin/setup)
penciled: listening on http://[::]:3003
penciled: admin setup is open at /admin/setup and requires PENCILED_SETUP_CODE
```

(Use your own code, not this one.) Or set the owner password from the
command line before anything is public: `penciled admin password`.

## 10. Backup and restore

Everything is in the data folder:

| In the data folder | What it is |
|---|---|
| `config.toml` | Business, service area, calendars and mail settings |
| `types/*.toml` | One file per event type |
| `brand/` | Your logo, once you upload one |
| `secrets/` | Owner password hash, mail password, Google keys (readable only by penciled) |
| `penciled.db` | Bookings, and a copy of calendar busy time (with `-wal` and `-shm` beside it while running) |

Keep a copy somewhere else, such as another computer or a USB drive. It
holds your customers' names, phone numbers and addresses, and your passwords: store it as
carefully as the server. The commands below make a backup that only you can
read.

### Back up the program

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

### Back up Docker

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

### Restore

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

### Check the restored copy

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

### If something is wrong

Go back to the data you had before the restore. If you were going back to an
older version, install the newer one again first, because that data has been
updated. Stop penciled, then:

- the program or systemd: rename the restored folder, for example to
  `data-restored`, give the `-before-` folder its old name (`data`, or
  `/var/lib/penciled`), and start penciled;
- Docker: rename `compose.override.yml` to `compose.override.yml.off`, or if you
  had one before, put the earlier name back in it. Then run
  `docker compose up -d`.

### Why sending is paused after a restore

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

## 11. Updating

[Back up](#10-backup-and-restore) first: you need that backup if you want to go
back. The data folder carries over: a new version updates the database by itself
on start, and never changes your settings files.

### Option A: the program

Download and check the new archive as in step 1, stop penciled, unpack the new
`penciled` over the old one and start it again. With systemd, `install` it to
`/usr/local/bin/penciled` again and run `systemctl restart penciled`.

### Docker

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

### Going back to an older version

Never start an older version on updated data. It may open without an error, but
it does not know what the newer version changed. Put back the backup you made
before the update **before** you start the older version.

Appointments made since that backup are not in it, so write down the new ones
first.

**The program.** Stop penciled. Download the older version's archive from
[Releases](https://github.com/Lipford-Dutch/penciled/releases), check it as in
[step 1](#1-install), and unpack its `penciled` over the newer one. With systemd,
stop it with `systemctl stop penciled` and `install` the older program to
`/usr/local/bin/penciled`. Do not start it yet: follow [Restore](#restore) with
the backup from before the update.

**Docker.** In the `penciled` folder, with the version you had:

```console
$ docker compose stop
$ git checkout v0.3.2
$ docker compose build
```

Then follow [Restore](#restore) from step 2, with the backup from before the
update. Without Git, use the folder you kept from the older version, under the
old name, and run the same `stop` and `build` in it.

v0.2.0 and earlier cannot pause sending. Leave out the `outbound pause` command
there; penciled then sends from the moment it starts.

### Updating from v0.1.0

The port penciled listens on changed from 8080 to 3003. Point your reverse proxy or tunnel at the new one,
or keep the old one with `addr = "127.0.0.1:8080"` under `[server]` in
`config.toml` (systemd: `PENCILED_ADDR`; Docker: `PENCILED_PORT=8080`). Copy
the new `penciled.service` too, since it sets the port.

## Checking on it

- The dashboard shows calendar and mail status.
- `penciled check` checks every file, calendar and the mail server and says
  what is wrong.
- `GET /healthz` answers 200 while bookings can be taken, and
  `penciled healthcheck` asks it from the same computer (exit 0 or 1). What
  it reports is in [operations.md](operations.md).

# Part 2: the same setup by files and commands

Everything the admin does is saved in the data folder's text files, so you
can do it all by hand, or have a script or an assistant write them.
[config.md](config.md) describes every setting.

1. Make a data folder with a working sample (a visit type, a meeting type
   and a sample service area to edit):

   ```console
   $ ./penciled init ./data
   initialized ./data
   $ ./penciled check
   ok (2 event types)
   mail: not configured
   $ ./penciled types
   estimate-visit  window  60m  America/New_York  Estimate visit
   intro-call      exact   30m  America/New_York  Intro call
   ```

2. Edit `data/config.toml` (business name, time zone, service area) and
   `data/types/*.toml` (one file per event type; the file name is the link,
   `estimate-visit.toml` is `/estimate-visit`). Run `./penciled check`
   after each change; it names the file and setting that is wrong.

3. Set the owner password, which also closes the setup page. It asks twice,
   or reads two lines from a pipe:

   ```console
   $ printf "%s\n%s\n" "cli-owner-password-1" "cli-owner-password-1" | ./penciled admin password
   owner password updated; all admin sessions signed out
   ```

4. Mail: put the password in a file only you can read, then add `[mail]` to
   `config.toml` ([config.md](config.md#mail-optional) has an example):

   ```console
   $ mkdir -p data/secrets && chmod 700 data/secrets && printf "%s\n" "app-pass-1234" > data/secrets/smtp_password && chmod 600 data/secrets/smtp_password
   $ ./penciled mail test
   sent test mail to owner@example.com
   ```

5. Calendars: add `[[calendar.ics]]` entries, and `[calendar.google]` with
   `penciled connect google` ([google-calendar.md](google-calendar.md)).
   Read them once:

   ```console
   $ ./penciled sync
   calendar ics:work: ok, synced under a minute ago
   $ ./penciled check
   ok (2 event types)
   calendar ics:work: ok, synced under a minute ago
   mail: ok
   ```

6. Try it before going live:

   ```console
   $ ./penciled slots estimate-visit --postal 32101 | head -3
   2026-12-07 08:00 EST to 10:00 (2 left)
   2026-12-07 10:00 EST to 12:00 (2 left)
   2026-12-07 13:00 EST to 15:00 (1 left)
   $ ./penciled day
   Thursday 2026-12-03 (America/New_York)
   (no jobs)
   ```

7. Start it with `./penciled serve`. Where it listens and its public
   address come from, in order: the `--addr` flag, then `PENCILED_ADDR` and
   `PENCILED_BASE_URL`, then `[server]` in `config.toml`, then the default
   `127.0.0.1:3003`. With no public address set, it is the address `serve`
   listens on, so `--addr 127.0.0.1:3791` gives `http://127.0.0.1:3791`. The data folder comes from `--data`, then
   `PENCILED_DATA`, then `./data`.

`penciled help` lists every command, and [Command line](reference/command-line.md)
explains them.
