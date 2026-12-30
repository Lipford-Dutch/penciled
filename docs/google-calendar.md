# Connecting Google Calendar

penciled can read your busy time from Google Calendar and put each appointment
on your calendar. It signs in with a key that **you** make in your own Google
account (Google calls it an OAuth client). That costs nothing, and no one
else's server sits between penciled and your calendar.

You do this once. It takes about ten minutes.

What penciled does with the access:

- Reads the events on the calendars you choose, as far ahead as any service can
  be booked, and treats them as busy. Events you marked *Free*, events you
  declined and cancelled events don't count.
- Puts each appointment on the calendar you choose, moves it when the
  appointment is rescheduled and deletes it when it is cancelled. The event has
  the customer's name and email address, and when there is one, their phone
  number, note, crew, address and how you meet.
- For services that offer **Google Meet**, asks Google for a new Meet link for
  each appointment and emails it to the customer.
- Lists your calendars, so you can choose from them.

It never invites the customer through Google. penciled sends its own email.

## Which way to go

| Your setup | Use |
|---|---|
| penciled has a public `https` address (most installs, and every Docker install) | [Connect in the admin](#connect-in-the-admin) |
| No public address yet, and a computer with a browser | [Connect from the command line](#connect-from-the-command-line) |

The two need different kinds of key from Google, so choose before you start.

## Connect in the admin

### 1. Copy your redirect address

1. Open **Calendars & email → Calendars** and find **Google Calendar**.
2. Copy **Authorized redirect URI**. It is your public address followed by
   `/admin/calendars/google/callback`, for example
   `https://book.example.com/admin/calendars/google/callback`.

If it doesn't start with your real `https` address, set **Public booking
address** in **Settings** first. Google refuses `http` addresses, except on the
computer you are sitting at.

### 2. Make the key at Google

Google has a short way for an app that only you sign in to, called
**Personal mode**.

1. Sign in to the Google account whose calendar penciled should use, then open
   <https://console.cloud.google.com/auth/overview/personal>.
2. Create a new Personal mode project, or choose one you already have.
3. For **Application type** choose **Web application**.
4. Under the authorized redirect URIs, paste the address you copied. It must
   match exactly.
5. Accept the terms and click **Continue**.
6. Copy the **Client ID** and the **Client secret**. Google shows the whole
   secret only this once.
7. Turn on the calendar service for the project: open *APIs & Services →
   Library*, search for "Google Calendar API" and click **Enable**.

If Google does not offer you Personal mode, see
[Without Personal mode](#without-personal-mode).

### 3. Connect

1. Back in penciled, paste the **Client ID** and **Client secret** and press
   **Save credentials**.
2. Press **Connect Google Calendar**. Google asks you to sign in and allow
   access. Use the same Google account as in step 2.
3. You come back to **Calendars**, which now says **Google Calendar connected.**

### 4. Choose your calendars

Nothing is read or written until you do this.

1. Under **Count events as busy on**, tick each calendar that should block
   times.
2. Under **Write confirmed appointments to**, choose the calendar that gets
   your appointments, or **Do not write appointments to Google**.
3. Press **Save calendar selection**.

**Sync status** at the top lists each calendar you ticked, with **Synced**
beside it. While penciled runs, it reads them again every 15 minutes.

## Connect from the command line

Use this when penciled has no public address yet. Run the commands in the
folder that holds your `data` folder, on a computer with a browser.

### 1. Make a Desktop app key

Follow [Make the key at Google](#2-make-the-key-at-google), but for
**Application type** choose **Desktop app**. It needs no redirect address, so
skip that step.

### 2. Tell penciled about it

Put the client secret in a file only you can read, inside the data folder:

```sh
mkdir -p data/secrets && chmod 700 data/secrets
printf '%s\n' 'GOCSPX-your-secret' > data/secrets/google_client_secret
chmod 600 data/secrets/google_client_secret
```

Then add to `config.toml`:

```toml
[calendar.google]
client_id = "1234-abc.apps.googleusercontent.com"
client_secret_file = "secrets/google_client_secret"
busy = ["primary"]   # calendars whose events block time
write = "primary"    # the calendar that gets appointments; "" turns this off
```

`primary` is your main calendar. See [config.md](config.md#calendar-optional)
for every key.

### 3. Sign in

```sh
penciled connect google
```

penciled prints a Google address and tries to open it in your browser. Sign in,
allow access, and the browser shows "penciled: signed in". penciled then lists
your calendars and their ids. Use those ids in `busy` and `write`, for example a
shared team calendar `abc123@group.calendar.google.com`.

The sign-in is saved in `data/secrets/google-token.json` (readable only by
you). It is never printed, logged, or put in the config file or the database.

If your browser is on a different computer from the one running
`penciled connect google` (you are signed in to the server over SSH, say),
use `--no-browser`, open the printed address in your own browser and allow
access. The browser then fails to load a page whose address starts
`http://127.0.0.1:<port>/?state=...&code=...`; that is expected, because
that address is on the server. Copy the whole address from the address bar
and, within five minutes, fetch it on the server in a second terminal:

```sh
curl 'http://127.0.0.1:<port>/?state=...&code=...'
```

It answers "penciled: signed in" and the waiting `connect google` finishes.
Treat that address like a password until you have used it; it works once.

If penciled runs on a server without a browser, you can instead run
`connect google` on your own computer against a copy of the data folder. Then copy
`secrets/google-token.json` to the server with the same permissions (`chmod
600`), owned by the user penciled runs as. Use `--no-browser` to print the
address only. In a container, [connect in the admin](#connect-in-the-admin)
instead.

Then read your calendars once and check everything:

```sh
penciled sync
penciled check
```

`check` prints one line per calendar, for example
`calendar google:primary: ok, synced 2m ago`. While `serve` runs, penciled
reads your calendars again every `refresh` (15 minutes unless you change it).

## Without Personal mode

Use this if Google does not offer Personal mode to your account.

1. In the Google Cloud Console create a project, then open *Google Auth
   Platform* and fill in the app name and your email address.
2. Under **Audience**, choose user type **External**.
3. Under **Data Access**, add the two
   [permissions penciled asks for](#which-permissions-penciled-asks-for-and-why).
4. Under **Clients**, create a client. Choose **Web application** and add the
   redirect address if you connect in the admin, or **Desktop app** if you use
   the command line. Copy its client ID and secret.
5. Enable the Google Calendar API (*APIs & Services → Library*).
6. Back under **Audience**, click **Publish app** so its status is
   **In production**. **Don't skip this.** While the status is *Testing*,
   Google ends your sign-in after 7 days, and you would have to connect again
   every week.

When you sign in, Google says it **hasn't verified this app**. That is about
the app you just made yourself. Click *Advanced*, then *Go to &lt;your app
name&gt; (unsafe)*, and continue. Google also limits such an app to 100 users,
which doesn't matter when only you sign in.

## Google Meet links per appointment

Once Google Calendar is connected and appointments are written to a Google
calendar, any service can offer **Google Meet** under **How you meet**. Until
then the box is grey.

- When a customer books, the appointment is confirmed right away. Until the
  link is ready, the confirmation page says *"Your Google Meet link is on its
  way by email"*.
- penciled waits up to 60 seconds for the link, so it is normally in the
  confirmation email. If Google takes longer, the confirmation goes first and
  a second email, **"Your meeting link"**, follows with the link.
- After that the link is on the confirmation page, in reminders, in the
  calendar file, and in the admin with a **Join** button.
- Rescheduling keeps the same link. Cancelling deletes the Google event.
- If Google does not make a link, the appointment still stands. The reason is
  on the appointment's page and under **Delivery**. Retry it there, or type a
  link into **Meeting link** on the appointment's page and press **Save meeting
  link**. penciled emails it to the customer.

## When something goes wrong

### Google sign-in has expired

**Calendars** says **Needs attention** and "Google sign-in has expired". (It
also names a command. You don't need it if you connected in the admin.)
penciled keeps using the busy time it last read, so nothing you had then is
offered again, but it can't see newer events or write appointments to Google.

If you connected in the admin:

1. Open **Calendars & email → Calendars**. Google Calendar may still say
   **Connected**.
2. Press **Disconnect Google**, then **Disconnect Google** again to confirm.
   Your client ID, secret and choice of calendars are kept.
3. Press **Connect Google Calendar**, sign in and allow access.
4. Check that **Sync status** says **Synced**. If it doesn't yet, press
   **Sync now**.

If you connected from the command line, run `penciled connect google` again,
then `penciled sync`.

Appointments made in the meantime are written to your calendar after you
connect.

It usually happens because you removed penciled's access in your Google
account, you changed your password, or the app's status at Google is still
*Testing* ([Without Personal mode](#without-personal-mode), step 6).

### Google shows an error when you connect

| Google says | What to do |
|---|---|
| `redirect_uri_mismatch` | The address at Google is not exactly the **Authorized redirect URI** on **Calendars**, or the key is a **Desktop app** one. Correct the address, or make a **Web application** key. |
| `client_user_mismatch` | You signed in with another Google account. A Personal mode key works only for the account that made it. |

### Other problems

- **"Never synced, so online booking is paused"**: penciled has not yet read
  this calendar. Until it has, it offers no times at all rather than times
  that might be taken. Press **Sync now** (or run `penciled sync`) and read the
  reason.
- **"Last sync failed (using older busy time)"**: penciled goes on with what it
  last read, and tries again by itself. It never opens times because a calendar
  can't be reached.
- **An appointment is not on your calendar**: the appointment stands, and
  penciled keeps trying. **Delivery** shows what is waiting and why.

## Disconnecting

Open **Calendars**, press **Disconnect Google** and confirm, or run
`penciled connect google --disconnect`. Either deletes the saved sign-in.
**Remove Google credentials** also deletes the client ID and secret.

To take away penciled's access at Google too, remove the app at
<https://myaccount.google.com/permissions>.

## Which permissions penciled asks for, and why

| Scope | Why |
|---|---|
| `https://www.googleapis.com/auth/calendar.events` | "View and edit events on all your calendars": reading busy time from the calendars in `busy` and writing bookings to `write` |
| `https://www.googleapis.com/auth/calendar.calendarlist.readonly` | "See the list of Google calendars you're subscribed to": showing calendar ids after sign-in |

Narrower choices were considered. `calendar.events.owned` only covers
calendars you own, so it could not read busy time from a calendar shared with
you. `calendar.events.freebusy` and `calendar.freebusy` can't write.
`calendar.app.created` only reaches calendars the app itself created. penciled
reads events, not the free/busy service, so that it can recognise and skip the
events it wrote itself.
