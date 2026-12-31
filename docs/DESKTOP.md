# Desktop app

The desktop app runs penciled on your own computer, without a terminal. Use it
to try penciled, to keep your own appointments, or to work with a penciled
server you already have.

**The desktop app alone does not put your booking page online.** The page is
only on your computer, and stops when you quit. To take bookings online, run
penciled on a computer that stays on: see
[Running a standalone server](install.md#running-a-standalone-server). You can
then use the app to [open that server](#use-it-with-a-server).

## Install and set up

1. Download the file for your computer from [Install](install.md#desktop-app)
   and open it.
2. Open **Penciled**. The first time, you see **Set up your booking page**, with
   the setup code already filled in.
3. Answer the questions. You must choose how you meet customers, since nothing is
   chosen for you, and type a password of at least 12 characters twice.
   [First-run setup](guide/first-run.md) explains the rest.
4. Press **Finish setup**.

You are now in the admin, the same one as in a browser:
[The admin at a glance](admin.md).

## Every day

Open **Penciled** and sign in with your owner password if it asks. You land in
the admin.

To see what your customers see, choose **Workspace → Open Booking Page**. To
come back, choose **Workspace → Open Admin**. Both work on a
[server](#use-it-with-a-server) too.

Before you finish setup, the booking page says **No services are open for booking
right now.** and **Open Admin** takes you back to the setup questions.

**Public booking link** on the Dashboard also goes to the booking page. Once you
have set a public address, it opens in your browser instead of the app.

## Use it with a server

1. In the menu, choose **Workspace → Switch Server / Workspace…**, or press
   `Cmd+Shift+S` on a Mac, `Ctrl+Shift+S` on Windows and Linux.
2. Press **Add a server**.
3. Type the **Server address**, such as `https://book.example.com`, with nothing
   after it. It must start with `https://`. Fill in **Name (optional)** if you
   like.
4. Press **Save and connect**, and sign in with that server's password. **Save**
   only adds the server to the list.

The app remembers the server you used last and opens it next time. To go back,
open the same menu and press **Connect** beside **Local workspace**. It can take
a few seconds. (The button says **Open** when you are already using the local
workspace.) What is on your computer and what is on the server stay separate:
nothing is copied between them.

If the server cannot be reached, you see **Could not reach the server**, with
**Retry**, **Switch server…** and **Use local workspace**. The app tries the same
server each time it starts, so you see this again until the server is back or
you press **Use local workspace**.

## Back up

This is for the **Local workspace**. A server has
[its own backup](install.md#10-backup-and-restore).

Everything is in one folder:

| Computer | Folder |
|---|---|
| Mac | `~/Library/Application Support/com.lipforddutch.penciled` |
| Windows | `%APPDATA%\com.lipforddutch.penciled` |
| Linux | `~/.local/share/com.lipforddutch.penciled` |

1. Quit Penciled.
2. Open the folder that holds it. On a Mac, in Finder choose **Go → Go to
   Folder…** and paste `~/Library/Application Support`. On Windows, press
   `Windows+R`, type `%APPDATA%` and press Enter. On Linux, open
   `~/.local/share` in your file manager.
3. Copy the whole `com.lipforddutch.penciled` folder to another disk or a USB
   drive, and put the date in the copy's name.

The copy holds your customers' names, phone numbers and addresses, and your
passwords. Keep it somewhere safe.

### Put a backup back

1. Quit Penciled.
2. Rename the `com.lipforddutch.penciled` folder, for example to
   `com.lipforddutch.penciled-old`.
3. Copy your backup to the same place, and name it exactly
   `com.lipforddutch.penciled`.
4. Open Penciled and sign in with your owner password.
5. Look at **Appointments**. Anything booked, moved or cancelled after the backup
   is not in it.

If email or a calendar is connected, penciled goes on from the backup, so a
customer who cancelled since then could still get a reminder. Correct those
appointments straight away.

## Update

The app does not update itself.

1. [Back up](#back-up), then quit Penciled.
2. Download the new version from the
   [latest release](https://github.com/Lipford-Dutch/penciled/releases/latest).
3. Install it over the old one. On a Mac, drag it to Applications and choose
   **Replace**. On Windows and with the Linux package, open the file. With the
   AppImage, use the new file in place of the old one.
4. Open Penciled. Your appointments and settings are still there.

If an installer offers to delete the application data, leave that box empty:
that is your appointments and settings.

To go back to an older version, install it and
[put back the backup](#put-a-backup-back) from before the update, before you
open it. Never open an older version on updated data.

## If it does not start

You see **Could not start Penciled**, with the reason. Press **Retry**. If that
does not help, open `penciled.log` in the folder [above](#back-up): the last
lines say what went wrong.

## How it works

For whoever looks after your computers.

- **Local server.** The app starts its own copy of `penciled` on `127.0.0.1`
  and stops it when you quit or connect to a server. After a force quit it stops
  too. It first finishes what it is doing, so it can stay a few seconds longer
  than the app, or up to 45 seconds if it is sending an email and the mail
  server does not answer. If you open the app again before that, it waits,
  and says so after 3 seconds. It
  keeps one port per data folder in `local-ports.json`, and picks another only
  when that one is taken.
- **One server at a time.** Before it starts, the app stops a server that an
  earlier run left. If another copy of the app is open, or something else uses
  the folder, it starts nothing and says so. It finds a server that you started
  yourself by the database it has open. It cannot see one from v0.3.4 or older
  if another user of the computer runs it, if it runs on another computer that
  shares the folder, or if its program is not called `penciled`. A newer one
  locks the folder, so the app says that something uses it.
- **Public address.** `PENCILED_BASE_URL` is set to the local address only
  while `config.toml` has no `[server] base_url`. A new port never pauses
  sending: see
  [restore protection](operations.md#the-public-address-and-restore-protection).
- **Setup code.** The app makes a new one at each launch and fills it in. It is
  not written to `penciled.log`.
- **The data folder** holds `config.toml`, `penciled.db` (with `-shm` and `-wal`
  files beside it) and `penciled.log` after the first start, and `types` and
  `secrets` once you have set penciled up.
- **Saved servers** are in `server-profiles.json`, readable only by you on Mac
  and Linux. The file appears when you add your first server. On Linux, it and
  `local-ports.json` are in `~/.config/com.lipforddutch.penciled`; elsewhere they
  are in the data folder.
- **On Linux**, `XDG_DATA_HOME` moves the data folder and `XDG_CONFIG_HOME` the
  one with the saved servers, if you have set them.
- **Server addresses** must be `https://` with no path, user name or query.
  `http://` works only for `localhost` and `127.0.0.1`.
- **Links.** The window stays on the server you chose. Links to other sites
  open in your browser.
- **Passwords.** The app does not store them. You sign in on the server's own
  page, which keeps a session cookie as a browser does.
- **Web pages cannot control the app.** Its own commands work only from its
  built-in server list.
