# Connecting Google Calendar

penciled can read your busy time from Google Calendar and put each booking on
your calendar. It talks to Google with an OAuth client that **you** create in
your own Google Cloud project. That costs nothing, and no one else's server
sits between penciled and your calendar.

You do this once. It takes about ten minutes.

What penciled does with the access:

- Reads the events on the calendars you list under `busy`, from today to the
  furthest any event type can be booked, and treats them as busy. Events you
  marked *Free*, events you declined and cancelled events don't count.
- Creates an event on the calendar named by `write` for each booking, moves it
  when the booking is rescheduled and deletes it when the booking is cancelled.
  The event's description has the visitor's name, email address and note.
- For services that offer **Google Meet**, asks Google to create a fresh Meet
  link when the event is created, stores the link on the booking and emails it
  to the customer.
- Lists your calendars once, right after you sign in, so you can see their ids.

It never invites the visitor through Google; booking mail is penciled's job.

## Which way to go

| Your setup | Client type to create | How to sign in |
|---|---|---|
| penciled has a public `https` address (most installs, and every Docker install) | **Web application** | The **Connect Google Calendar** button on `/admin/calendars` ([step 3, option 1](#option-1-from-the-web-admin-admincalendars)) |
| No public address yet, and a computer with a browser | **Desktop app** | `penciled connect google` ([step 3, option 2](#option-2-from-the-command-line-penciled-connect-google)) |

Either way you first create the client in step 1. The paths below
(`data/secrets/...`) assume the data folder is `./data`; use yours.

## 1. Create the OAuth client

There are two ways. Use **Personal mode** if you can: it is simpler and avoids
every warning and limit below.

### Option A: Personal mode (recommended)

Personal mode is for an app only you will sign in to, which is exactly what a
penciled install is.

1. Sign in to the Google account whose calendar penciled should use, then open
   the Personal mode onboarding page:
   <https://console.cloud.google.com/auth/overview/personal>.
2. Create a new Personal mode project (or pick one you already have).
3. For **Application type** choose **Desktop app**.
4. Accept the terms and click **Continue**.
5. Copy the **Client ID** and the **Client secret** from the dialog. Google
   shows the full secret only this once; you can also click *Download JSON*.
6. Enable the Google Calendar API for the project: in the Cloud Console open
   *APIs & Services → Library*, search for "Google Calendar API" and click
   **Enable**.

Only the Google account that created a Personal mode app can sign in to it.
Signing in with any other account fails with `client_user_mismatch`. A project
can't be switched into or out of Personal mode later; to change, create a new
project.

### Option B: an External app, published to production

Use this if Personal mode is not offered to your account.

1. In the Cloud Console create a project, then open *Google Auth Platform*
   and fill in the app name and your email address.
2. Under **Audience**, choose user type **External**.
3. Under **Data Access**, add the two scopes penciled asks for (see below).
4. Under **Clients**, create a client of type **Desktop app** and copy its
   client ID and secret.
5. Enable the Google Calendar API (*APIs & Services → Library*).
6. Back under **Audience**, click **Publish app** so its status is
   **In production**. **Don't skip this.** While an External app is in
   *Testing* status, Google ends its sign-ins after 7 days and the refresh
   token stops working. penciled would then report
   "Google sign-in has expired" every week.

Because penciled asks for calendar scopes and you won't submit your private
app to Google for verification, an External app shows an **"unverified app"**
screen ("Google hasn't verified this app") when you sign in. That screen is
about your own app, which you just made. Click *Advanced*, then *Go to
&lt;your app name&gt; (unsafe)*, and continue. An unverified app is also limited to
**100 new users** over the project's whole life. Only you sign in, so this
limit doesn't matter.

## 2. Tell penciled about it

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
write = "primary"    # calendar bookings are written to; "" turns this off
```

You can use `client_secret_env = "SOME_VARIABLE"` in place of
`client_secret_file`. See [config.md](config.md#calendar-optional) for every key.

## 3. Sign in

You can connect Google Calendar either from the **web admin** (recommended when
penciled has a public HTTPS address) or from the **command line**. The two flows
use different OAuth client types in Google Cloud:

### Option 1: From the web admin (`/admin/calendars`)

The web admin redirects your browser back to `<base_url>/admin/calendars/google/callback`.
Google refuses a **Desktop app** client for a web redirect (`redirect_uri_mismatch`),
so create a **Web application** OAuth client instead:

1. In Google Cloud Console, under *Google Auth Platform → Clients*, choose
   application type **Web application**.
2. Under **Authorized redirect URIs**, add the exact redirect URI shown on
   `/admin/calendars`: `<base_url>/admin/calendars/google/callback` (for example
   `https://book.example.com/admin/calendars/google/callback`). Google requires
   `https://` for any non-loopback address; `http://localhost:<port>/...` and
   `http://127.0.0.1:<port>/...` are allowed for local testing.
3. Copy the **Client ID** and **Client secret** into `/admin/calendars`, click
   **Save credentials**, then click **Connect Google Calendar**.
4. After signing in, choose which calendars count as busy and which one receives
   bookings, then click **Save calendar selection**.

> **Personal mode note:** if Google's Personal mode onboarding only offers a
> **Desktop app** client for your account, use Option 2 (`penciled connect
> google`) instead, or create an External app published to production with a
> **Web application** client.

### Option 2: From the command line (`penciled connect google`)

Use a **Desktop app** client (Option A or B above) and run this on a machine
with a browser:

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
address only. In a container, use option 1 instead.

Then read your calendars once and check everything:

```sh
penciled sync
penciled check
```

`check` prints one line per calendar, for example
`calendar google:primary: ok, synced 2m ago`. While `serve` runs, penciled
reads your calendars again every `refresh` (15 minutes unless you change it).

## Google Meet links per appointment

Once Google Calendar is connected and calendar write-back (`write`) is set to
a Google calendar, any service can offer **Google Meet** under *How you meet*
(`method = "google_meet"` in its TOML file). Without Google connected and
write-back on, the option is disabled in the admin and saving a service that
requires it is refused.

How it works:

- When a customer books a Google Meet appointment, penciled confirms the
  booking right away without waiting on Google. Until the link is ready, the
  confirmation page says *"Your Google Meet link is on its way by email"*.
- In the background, penciled creates the Google Calendar event with
  `conferenceData.createRequest` (`hangoutsMeet`) and `conferenceDataVersion=1`,
  reads back the Meet link, and stores it on the appointment. penciled never
  adds the customer as a Google attendee.
- The confirmation email waits briefly (up to 60 seconds) for the link. If the
  link arrives in time, it goes out in the confirmation email; otherwise the
  confirmation goes out first and a follow-up **"Your meeting link"** email
  (with an updated `.ics` invite) is sent as soon as the link arrives.
- Once stored, the link appears on the confirmation page, in reminders, in the
  `.ics` file, in the admin (with a **Join** button), and in the API and MCP.
- Rescheduling updates the Google event with `PATCH` and keeps the same Meet
  link. Cancelling deletes the Google event as usual.
- If creating the Meet link fails, the appointment stays confirmed. The error
  shows on `/admin/delivery` and on the appointment's admin page, where you can
  retry or enter a link by hand (`https://` only), which is then emailed to the
  customer.

## When something goes wrong

- **"Google sign-in has expired; run `penciled connect google`"**: Google
  stopped accepting the saved sign-in. `penciled sync`, `penciled check` and
  `/admin` report this message, while public `/healthz` returns only an
  aggregate status (`degraded` if a prior sync succeeded, or `unavailable` if
  it never synced) so unauthenticated callers never see calendar IDs or error
  details. penciled keeps the busy time it last read. Common causes: the app is still in
  *Testing* status (see Option B, step 6), you removed penciled's access in
  your Google account, or you changed your password. Run
  `penciled connect google` again.
- **"never synced, so no times are offered"**: penciled has not yet read this
  calendar successfully. Until it has, it offers no times at all rather than
  times that might be taken. Run `penciled sync` and read the error.
- **A calendar fails later**: penciled keeps using the busy time it last read
  and `check` says how old it is. It never opens times because a calendar is
  unreachable.
- **A booking did not reach your calendar**: the booking stands. penciled
  retries the calendar write on every sync, and `check` shows how many are
  waiting and why.

To disconnect, run `penciled connect google --disconnect`. It deletes the
saved token. To withdraw penciled's access on Google's side too, remove the
app at <https://myaccount.google.com/permissions>.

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
