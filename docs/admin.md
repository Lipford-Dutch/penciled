# Web Admin

penciled includes a built-in web admin at `/admin` on the same server that
serves your booking pages. Everything works in a plain browser on a phone or
desktop without JavaScript.

## First-run setup

When you start `penciled serve` on a fresh data folder with no owner password
yet, every `/admin` address redirects to `/admin/setup`. The setup page walks
through:

0. Entering the setup code from penciled's log (see below).
1. Creating your owner password (at least 12 characters).
2. Setting your business name and default time zone.
3. Creating your first event type (defaulting to an arrival-window visit).

Once the owner password is saved, `/admin/setup` is permanently closed (404).
You land on the dashboard, which lists what is left before you share your
booking link: mail, a calendar (optional), your public address and a test
booking. The list goes away once the rest are done.

### The setup code

The setup page asks for a setup code before it accepts a password, so that
a stranger who finds a new install before you do cannot make themselves its
owner. While no password exists, penciled makes a new code each time it
starts and prints it in its log:

```
penciled: admin setup is open at /admin/setup; setup code: k3td-9xwq-4hmn-p7ra
```

Read it where the log goes: the terminal you started `penciled serve` in,
`docker compose logs` or `journalctl -u penciled`. Only someone who can read
that log can finish setup. After five wrong codes from one address, setup
waits 15 minutes.

To choose the code yourself, set `PENCILED_SETUP_CODE` in the environment
before starting `penciled serve`; penciled then asks for yours and does not
print it:

```bash
PENCILED_SETUP_CODE="pick-a-long-one-time-code" penciled serve
```

The desktop app makes a code each launch and opens the setup page with it
already filled in, so you never type it. That happens only for the desktop
app: it needs `PENCILED_SETUP_PREFILL=1` (which only the app sets), a code
from `PENCILED_SETUP_CODE`, a request straight from this computer with no
proxy headers, and the same code in the page's address. A server install
asks for the code exactly as above.

## Paused sending

After a restore to another public address (see
[install.md](install.md#10-backup-and-restore)), every admin page shows
**Outbound delivery is paused** with the number of held emails, Google
Calendar writes, CalDAV calendar writes and webhook deliveries. **Resume
sending** opens a confirm page that lists what will go out and the public
address penciled will record as this install's own. Resume only on the live
copy: a restored backup or test copy would email real customers.
**Keep paused** leaves everything held. `penciled outbound resume` does the
same from the command line.

With Docker Compose put `PENCILED_SETUP_CODE=...` in a `.env` file beside
`compose.yaml`; with systemd add it with `systemctl edit penciled`. See
[install.md](install.md#9-put-it-on-the-internet).

You can also skip the browser setup altogether by setting the password from
the command line first:

```bash
penciled admin password
```

It asks twice and does not show what you type. In the Docker image typing
cannot be hidden, so the command refuses to read it; pipe the password in:

```bash
printf '%s\n' 'your password' | docker compose exec -T penciled /penciled admin password
```

## Signing in and resetting the password

- Sign in at `/admin/sign-in`. Sessions last 30 days (extended on use, up to 90
  days) and are stored as SHA-256 hashes in `penciled.db`.
- Sign-in attempts are rate-limited (5 failures per address and 30 across all
  addresses in 15 minutes). Behind a reverse proxy on the same machine or a
  private network (Caddy, a Cloudflare Tunnel, a Docker network), the
  address counted is the visitor's, taken from the last entry the proxy adds
  to `X-Forwarded-For`, so a stranger's wrong guesses do not lock you out.
  When penciled is reached directly, that header is ignored.
- The sign-in cookies are marked `Secure` when the request itself arrived
  over https: TLS on the connection, or `X-Forwarded-Proto: https` from one
  of those trusted proxies. A plain-http request, such as the desktop app's
  on `127.0.0.1`, gets cookies without it, whatever the public address is.
- Change your password any time under **Settings** (*Owner password*, at the
  bottom of the page), or reset it from the command line with `penciled admin password`. Changing the password
  signs out every active browser session.

## Files remain the source of truth

Every settings page in the web admin reads from and writes directly to
`config.toml` and `types/<slug>.toml` in your data folder:

- Each save is validated with the same rules as `penciled check` before any
  file is touched. Invalid input is refused with the field named.
- Each form carries a hash of the file as it was loaded. If you (or another
  tool) edited the file on disk in the meantime, the admin refuses to overwrite
  it and shows the current file beside your input.
- The admin writes files in a single canonical layout. Comments you added by
  hand to a file are not preserved if you later save that file in the admin.
- Secrets (the owner password hash, SMTP password, Google client secret and
  Google OAuth token) are stored under `secrets/` with mode `0600` and are
  write-only in the admin: forms never display saved secrets back. Leave a
  secret field blank to keep the existing value.

## Pages

- **Dashboard (`/admin`):** today's and upcoming booking counts, calendar and
  mail status, your public booking link, and what is left to set up. While mail
  is off it says so in amber: people can still book, but nobody is emailed,
  and the booking page tells the customer to save the page instead.
- **Day sheet (`/admin/day`):** today's (or any day's) confirmed jobs in order
  with arrival windows, phone numbers, addresses, notes, answers to the
  booking questions, travel times between visits and job-status actions
  (**On the way** with an optional ETA note, and **Mark done**; see
  [Job status](#job-status)). When
  two or more crews are configured, the day sheet adds crew filters and groups
  jobs by crew with per-crew travel times. Tap a number to call, an address to
  open your maps app or an email address to write. **Print** gives a clipboard
  sheet with checkboxes (without JavaScript, use your browser's own print
  command).
- **Bookings (`/admin/bookings`):** upcoming and past bookings (paged), with a
  crew filter when two or more crews exist. Open any booking to see its phone
  number, address, note, answers to the booking questions, mail log, reminder
  emails (scheduled, sent, skipped or not sent because the booking was
  cancelled or moved) and calendar write-back state, send **On the way** /
  **Mark done** updates, reassign a crew (when multi-crew is configured), or
  reschedule or cancel on the customer's behalf (sending email and updating
  Google and CalDAV calendars). Cancelling asks you to confirm first.
- **Crews (`/admin/crews`, linked from Settings):** add, edit, pause or remove
  crews, bind per-crew calendars and set optional per-crew weekly hours. When
  no crews are configured, the rest of the admin stays uncluttered with zero
  crew chrome.
- **Event types (`/admin/event-types`):** create, edit, pause and resume exact
  and arrival-window event types, their descriptions, weekly hours, windows, daily caps, travel
  buffers, reminder emails and booking questions (see below).
- **Calendars (`/admin/calendars`):** add or remove ICS feeds, enter Google
  OAuth credentials, connect or disconnect Google Calendar through the web
  redirect flow (`/admin/calendars/google/callback`), choose busy and write
  calendars, add, edit or remove Apple iCloud and other CalDAV calendars, and
  trigger a sync. A CalDAV calendar is signed in to before it is saved; enter
  the server's address (`https://caldav.icloud.com/`) and penciled lists the
  account's calendars to pick from. Its password (for iCloud, an app-specific
  password) is stored in `secrets/caldav_<name>_password` and never shown
  again; leave it blank when editing to keep it. See [caldav.md](caldav.md).
- **Mail (`/admin/mail`):** configure SMTP settings and send a test message.
- **Settings (`/admin/business`):** business name, optional business phone and
  email (shown to visitors when booking is paused or a page cannot be shown),
  default time zone, 12-hour or 24-hour clock format, public booking address (`base_url`; while
  `PENCILED_BASE_URL` is set, that wins), service-area postal codes,
  out-of-area message, zones and travel-time table, booking limits (per
  internet address, per email address and reschedules per booking), and the
  owner password.
- **Brand and embed (`/admin/brand`, linked from Settings):** your accent
  color (checked for WCAG AA contrast when you save; the page says which
  button text penciled picked and the ratios it reached), a PNG, JPEG or WebP
  logo of at most 256 KB (SVG is refused), the websites allowed to show your
  booking pages in an iframe, and a copy-ready `<iframe>` for each enabled
  event type. With no website listed, no site can frame the pages. The admin
  is never framed. See [config.md](config.md#brand-optional).

Each event type can also set **Online changes close** (`cancel_cutoff`):
how long before the start a customer can no longer cancel or reschedule from
their link. Inside it their booking page says to contact you and shows your
business phone and email; you can still change the booking here.

## Reminder emails and booking questions

Both are set per event type on its edit page.

- **Reminder emails:** enter up to 3 times before the booking, separated by
  commas, such as `24h, 2h` (from `15m` to `168h`). Leave it blank for none.
  Reminders go to the customer only, while mail is on, and only for the time
  the booking still has: cancelling stops them and rescheduling moves them.
  While outbound delivery is paused they wait, and a booking that has started
  by the time you resume gets none. A change applies to bookings made or moved
  afterwards. See [Reminder emails](config.md#reminder-emails).
- **Questions on the booking form:** up to 5 rows. Give each a question, an
  answer type (short text, choice from a list, or a yes-or-no checkbox) and,
  for a choice, 2 to 10 options one per line. **Required** means a text or
  choice must be answered and a checkbox must be ticked. Clear a question to
  remove it. A new question's key is made from its wording and kept when you
  reword it, so earlier answers stay matched. Questions are asked on your
  public booking page and on **New booking**. See
  [`[[question]]`](config.md#question-optional).

## Job status

**On the way** and **Mark done** are offered only for appointments at the
customer's address (services with `needs_address`). **On the way** is offered
on the appointment's own day, in the business time zone, until it ends;
**Mark done** from its start onward. At other times the buttons are hidden
and the server refuses with a short message.

The customer's email and the `booking.on_the_way` / `booking.completed`
webhooks wait 2 minutes before they go out. Until then the Schedule and the
appointment page show **Sending in a moment — Undo**; **Undo** clears the
status and nothing is sent. The wait is stored with the queued email, so a
restart does not send it early or lose it. When the email or webhook is
finally sent, it is skipped if the appointment was cancelled, moved to
another start, or its status undone in the meantime. After **Done** on the
Schedule you return to the same appointment on the page.

Moving an appointment to a new start clears **On the way** and **Done**, so
they can be sent again for the new day. A customer cannot cancel or
reschedule an appointment marked done; you still can.

## Book for a customer

Choose **New booking** on Bookings or the day sheet. The day sheet carries
over the date you are viewing. Select an event type and date, enter the
postal code for a visit, then choose **Find times**. Times use the business
time zone. The usual minimum notice applies unless you tick **Book anyway**.

Pick a time, enter the customer's name and email, answer the event type's
questions, and add a note if needed.
Visits also require a phone number, street and city. To change a postal code,
find times again so the service area and travel time can be checked.

**Create booking** rechecks availability before confirming. If someone else
took the last place, choose another time. A repeated submission of the same
form creates only one booking. Confirmation mail, Google Calendar updates
and booking webhooks follow the same delivery settings and restore pause
as online bookings.

**Book anyway** lets you book a phoned-in or urgent appointment outside the
public rules. Tick it, choose **Continue**, then enter any start time (and,
for an arrival-window service, the time the window ends). Minimum notice, how
far ahead, weekly hours, window capacity and the daily cap are not applied;
the service area still is. If the time overlaps another appointment or busy
time on a calendar (or a calendar cannot be read), the overlaps are listed
first and **Book anyway** goes ahead. The appointment is recorded as made by
you, and mail, calendar write-back and webhooks follow as for any booking.

## Change availability for one day

Open **Settings → Days off and custom hours**. Under **Add a date**, choose
a date and optionally name it. Leave **Closed** selected for a day off or
choose **Custom hours** and enter ranges such as `09:00-12:00, 13:00-15:00`.
Choose **Save date**. Edit a saved date in place, or use **Remove** to
return to weekly hours.

The change applies across all event types in the business time zone.
Review the day sheet for existing appointments. Closing a date leaves them
confirmed. See [the configuration guide](config.md#override-optional) for
arrival windows and other scheduling rules.
