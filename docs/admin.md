# Web Admin

penciled includes a built-in web admin at `/admin` on the same server that
serves your booking pages. Everything works in a plain browser on a phone or
desktop without JavaScript.

## First-run setup

When you start `penciled serve` on a fresh data folder with no owner password
yet, every `/admin` address redirects to `/admin/setup`. The setup page walks
through:

1. **How do you meet customers?** *I meet them* (video, phone or my office),
   *I go to them*, or *Both*. This sets the business mode (see below).
   Optionally paste your video meeting link (a Zoom personal room, Teams,
   Meet or Whereby link) for the first service.
2. Entering the setup code from penciled's log (see below) and creating your
   owner password (at least 12 characters).
3. Setting your business name and time zone. With JavaScript on, the time
   zone starts at your browser's own. **Close on US national holidays** is
   ticked by default.

penciled then creates your first service:

- *I meet them* or *Both*: **Intro call**, exact start times, 30 minutes,
  Monday to Friday 09:00 to 17:00, met by **Video call** on your link when
  you gave one, otherwise **We call you**.
- *I go to them*: **Estimate visit**, arrival windows 08:00–10:00,
  10:00–12:00, 13:00–15:00 and 15:00–17:00, hours 08:00 to 17:00, met
  **At your address** (the customer's address required).

If the data folder already has a service by that name, it is kept as it is.

Once the owner password is saved, `/admin/setup` is permanently closed (404).
You land on the dashboard, which lists what is left before you share your
booking link: email, a calendar (optional), your public address and a test
appointment. The list goes away once the rest are done.

### Business mode

**Settings → Business → How you meet customers** changes the mode at any time
(`[business] mode` in [config.md](config.md)):

- **I meet them** (`meetings`): the admin hides the service area, zones and
  travel table, crews, the "At your address" meeting method, travel
  lines on the schedule, and the **On the way** and **Done** actions. Nothing
  already set up is removed, and saving a page keeps the hidden settings.
- **I go to them** (`visits`) and **Both** (`both`, also what a config without
  the key means): everything shows.

The mode only changes the owner's pages. Booking pages, the command line and
the API work the same in every mode.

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
- Change your password any time under **Settings → Password**, or reset it from
  the command line with `penciled admin password`. Changing the password signs
  out every active browser session.

## Files remain the source of truth

Every settings page in the web admin reads from and writes directly to
`config.toml` and `types/<slug>.toml` in your data folder. Each page names its
file under **Advanced: where this is stored** at the bottom.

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

The top of every page links to **Today**, **Appointments**, **Services**,
**Calendars & email** and **Settings**. On a narrow screen the links wrap onto
a second line. Settings has its own row of links: **Business**, **Days off**,
**Crews** (not in meetings mode), **Brand & embed**, **Integrations** and
**Password**.

- **Dashboard (`/admin`, the business name at the top left):** today's and
  upcoming appointment counts, calendar and email status, your public booking
  link, and what is left to set up. While email is off it says so in amber:
  people can still book, but nobody is emailed, and the booking page tells the
  customer to save the page instead.
- **Today (`/admin/day`):** the schedule for today (or any day) with the
  confirmed appointments in order, phone numbers, addresses, how you meet
  (with a **Call** or **Join** button), notes, answers to
  the booking questions, travel times between visits and visit-status actions
  (**On the way** with an optional ETA note, and **Mark done**; see
  [Visit status](#visit-status)). When two or more crews are configured, the
  schedule adds crew filters and groups appointments by crew with per-crew
  travel times. Tap a number to call, an address to open your maps app or an
  email address to write. **Print** gives a clipboard sheet with checkboxes
  (without JavaScript, use your browser's own print command). **Close this
  day** stops new appointments on that date (see
  [Close this day](#close-this-day)). **Week** opens the week view for that
  date.
- **Week (`/admin/week`):** a Monday-to-Sunday view of the week in your
  business time zone and clock format, linked from **Today** and
  **Appointments**, with **Prev**, **This week** and **Next** navigation. Each
  appointment shows its time or window, customer, service and how you meet (plus its crew
  when crews are configured and not in meetings mode) and links to the
  appointment page. Closed days and holidays are shaded and labelled. On phones
  the columns stack into a day-by-day list; printing fits the seven columns on
  one landscape page.
- **Appointments (`/admin/bookings`):** upcoming and past appointments
  (paged), with a crew filter when two or more crews exist, a link to the
  **Week** view, and **Export CSV** (`/admin/bookings/export`) for the current
  tab or a chosen date range. See [Find a customer](#find-a-customer) for the
  search box and a customer's history. CSV exports are UTF-8 with RFC 4180 quoting,
  include the meeting method and its details and one column per booking
  question label, and prefix cells starting with `=`, `+`, `-` or `@` with
  `'` to prevent spreadsheet formula injection. The **Where** column shows a
  visit's address or how you meet, with a **Call** or **Join** button. Open
  any appointment to see its phone number, address, how you meet, note,
  answers to the booking questions, email log, reminder emails (scheduled,
  sent, skipped or not sent because the appointment was cancelled or moved)
  and calendar write-back state, send **On the way** / **Mark done** updates,
  reassign a crew (when multi-crew is configured), **Change how you meet**
  (when the service offers more than one way; the customer is emailed and the
  calendar event updated), or reschedule or cancel on the customer's behalf
  (sending email and updating Google and CalDAV calendars). Cancelling asks
  you to confirm first and lets you add an optional reason (shown to the
  customer when you cancel; a reason the customer writes when they cancel
  shows to you, in your email and in the `booking.canceled` webhook, and
  never in calendar events).
- **Services (`/admin/event-types`):** create, edit, pause, resume, archive
  and restore services with exact start times or arrival windows, multiline
  descriptions, friendly duration inputs (minutes, hours or days), 12-hour or
  24-hour weekly hours and arrival windows, daily caps, travel buffers,
  **How you meet** (see below), reminder emails and booking questions (see
  below). Archiving hides a service
  from the list by default, turns its booking link into a "no longer available"
  page, and keeps existing appointments. A service with no recorded
  appointments can be permanently deleted after a confirm step.
- **Calendars & email (`/admin/connect`):** says whether a calendar and email
  are set up and links to **Calendars**, **Email** and **Delivery**:
  - **Calendars (`/admin/calendars`):** add or remove ICS feeds, enter Google
    OAuth credentials, connect or disconnect Google Calendar through the web
    redirect flow (`/admin/calendars/google/callback`), choose busy and write
    calendars, add, edit or remove Apple iCloud and other CalDAV calendars,
    and trigger a sync. Removing a calendar, disconnecting Google or removing
    Google credentials asks you to confirm first. A CalDAV calendar is signed in to before it is saved;
    enter the server's address (`https://caldav.icloud.com/`) and penciled
    lists the account's calendars to pick from. Its password (for iCloud, an
    app-specific password) is stored in `secrets/caldav_<name>_password` and
    never shown again; leave it blank when editing to keep it. See
    [caldav.md](caldav.md).
  - **Email (`/admin/mail`):** configure SMTP settings and send a test
    message.
  - **Delivery (`/admin/delivery`):** lists failed and held emails, reminder
    emails, calendar writes and webhook deliveries with the appointment, error
    and time, lets you retry individual items or retry all failed items at
    once, and links to **Resume sending** when outbound delivery is paused.
    Both retry buttons leave active webhook sends and the two-minute undo
    window for visit status changes alone. If penciled stops during a send,
    it retries automatically once it is running again and sending is enabled,
    usually within a minute and at most about six minutes. If a clock change
    leaves a send waiting longer, you can use **Retry** or **Retry all**,
    even if the first attempt never finished.
- **Settings → Business (`/admin/business`):** how you meet customers,
  business name, optional business phone and email (shown on the public
  booking pages, in customer email footers, and as the `Reply-To` address on
  customer emails—falling back to `mail.owner_to`), optional office address (for
  services met "At our office"), default time zone, 12-hour or
  24-hour clock format, national holidays, public booking address
  (`base_url`; while `PENCILED_BASE_URL` is set, that wins), appointment
  limits (per internet address, per email address and reschedules per
  appointment) and, unless in meetings mode, service-area postal codes,
  out-of-area message, zones and travel-time table.
- **Settings → Days off (`/admin/availability`):** see
  [Change availability for one day](#change-availability-for-one-day).
- **Settings → Crews (`/admin/crews`):** add, edit, pause or remove crews,
  bind per-crew calendars and set optional per-crew weekly hours. When no
  crews are configured, the rest of the admin stays uncluttered with zero
  crew chrome.
- **Settings → Brand & embed (`/admin/brand`):** your accent color (checked
  for WCAG AA contrast when you save; the page says which button text penciled
  picked and the ratios it reached; also styles customer email heading rules
  and buttons), a PNG, JPEG or WebP logo of at most 256 KB (SVG is refused;
  also embedded inline in customer emails), an optional plain-text custom
  email footer (up to 500 characters), the websites allowed to show your
  booking pages in an iframe, and copy-ready auto-height embed snippets for
  the all-services page and each enabled service. With no website listed, no
  site can frame the pages. The admin is never framed. See
  [config.md](config.md#brand-optional).
- **Settings → Integrations (`/admin/integrations`):** links to **API tokens**
  (`/admin/tokens`, see [api.md](api.md)) and **Webhooks** (`/admin/webhooks`).
- **Settings → Password (`/admin/password`):** change the owner password.

Each service can also set **Online changes close** (`cancel_cutoff`):
how long before the start a customer can no longer cancel or reschedule from
their link. Inside it their booking page says to contact you and shows your
business phone and email; you can still change the appointment here.

## How you meet

Each service's edit page has a **How you meet** section: tick every way the
appointment can happen, with each way's settings under its box.

- **At your address**: a visit (service area, travel time, arrival windows).
  It cannot be combined with other ways; make a separate service for visits.
  Hidden in meetings mode.
- **At our office**: the office address, or leave it empty to use the one in
  Settings → Business.
- **We call you**: the customer gives a phone number when booking. Optional
  words for the customer.
- **You call us**: the number to call, or leave it empty to use the business
  phone.
- **Video call**: a fixed `https://` link (a Zoom personal room, Teams, Meet,
  Whereby or any other), with optional words for the customer.
- **Google Meet**: a fresh link for each appointment, made by Google after the
  customer books. It needs Google Calendar connected and set to receive your
  bookings; until then the box is grey, with a link to set it up. See
  [google-calendar.md](google-calendar.md#google-meet-links-per-appointment).
- **Other**: what the customer is told, in your own words.

With one way ticked, the booking form asks nothing extra. With several, it
asks "How would you like to meet?", and the phone field shows only once
**We call you** is picked. Links, numbers and the office address are shown
to the customer only after booking: on the confirmation page with a
**Join the call**, tap-to-call or map link, in every email and calendar
file, and on your Google or CalDAV event. Each appointment keeps what it was
booked with; change it on the appointment's page. See
[config.md](config.md#meeting-optional) for the file keys.

## Find a customer

The search box on **Appointments** finds appointments by the customer's
name, email, phone, street, city or postal code, the customer's note and your
private note. Phone numbers match on their digits, so `555.123.4567`,
`(555) 123-4567` and `5551234567` find the same customer. A search covers
past, upcoming and cancelled appointments and lists them newest first; it runs
on the server and needs no script. **Export results as CSV** downloads the
same list.

Click **History** next to a customer, or their name on an appointment, to see
every appointment with that email (or that phone, when there is no email),
each with its status and a link, and their latest contact details. **Book
again** opens **New appointment** with their name, email, phone and address
filled in and their last service chosen (when it is still turned on).

### Edit customer details

**Edit customer details** on an appointment changes the customer's name,
email, phone, a visit's street, city and postal code, and the answers to the
booking questions. They are checked as the booking page checks them. A new
postal code outside your service area is saved with a warning, so you can
check you can still get there. How you meet is not changed here (use **Change
how you meet**).

For an appointment still to come, the Google or CalDAV calendar event is
rewritten with the new details. No email is sent to the customer unless you
tick **Email the customer the updated details**. Every edit sends a
`booking.updated` webhook.

### Private notes

Each appointment has a **Private note** for you alone, separate from the
customer's own note. It shows on the appointment page and on the schedule, and
search finds it. It is never sent in emails or `.ics` files, written to a
calendar event, shown on a public page, sent to webhooks, included in the CSV
export, or returned to a `read` or `book` API token or MCP read tool. Only an
`admin`-scope token sees it, as `private_note`.

## Reminder emails and booking questions

Both are set per service on its edit page.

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
  public booking page and on **New appointment**. See
  [`[[question]]`](config.md#question-optional).

## Visit status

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

Choose **New appointment** on Appointments or the schedule. The schedule
carries over the date you are viewing. Select a service and date, enter the
postal code for a visit, then choose **Find times**. Times use the business
time zone. The usual minimum notice applies unless you tick **Book anyway**.

Pick a time, enter the customer's name and email, choose how you meet when
the service offers several ways (with the customer's phone for **We call
you**), answer the service's questions, and add a note if needed.
Visits also require a phone number, street and city. To change a postal code,
find times again so the service area and travel time can be checked.

**Create appointment** rechecks availability before confirming. If someone else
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

Open **Settings → Days off**. Under **Add a date**, choose
a date and optionally name it. Leave **Closed** selected for a day off or
choose **Custom hours** and enter ranges such as `09:00-12:00, 13:00-15:00`.
Choose **Save date**. Edit a saved date in place, or use **Remove** to
return to weekly hours.

The change applies across all services in the business time zone.
Review the schedule for existing appointments. Closing a date leaves them
confirmed. See [the configuration guide](config.md#override-optional) for
arrival windows and other scheduling rules.

## Close this day

On the schedule (**Today**, or any day reached with **Prev** and **Next**),
**Close this day** at the bottom stops new appointments on that date, for a
day off or an emergency. It asks first, and lists the confirmed appointments
already on the date with links to each, so you can move or cancel them; they
stay booked until you do. Confirming adds a closed date under **Settings →
Days off** (a date with custom hours becomes closed). Remove it there to open
the day again.
