# Changelog

Notable changes to penciled. Releases are tagged `vX.Y.Z` on GitHub.

## Unreleased

### Updating

- **The Mac app now needs macOS 15 or newer.** v0.3.5 is the last version of the
  desktop app for an older Mac. The standalone server is not affected.
- **The Linux AppImage now runs on Ubuntu 24.04 and Debian 13 too.**
  v0.3.5's needed Ubuntu 26.04.

### Fixed

- **A repeated email can now be recognised as the same one (#154).** When a mail
  server takes an email but its answer never comes, penciled has to send it
  again. Every try now carries the same Message-ID, so that the customer's mail
  service can drop the second one. Whether it does is up to that service.
- **The desktop app says that it waits for an email on a second start too
  (#155).** After switching servers and back while an email was being finished,
  it could say only "Starting local Penciled server…" for up to a minute.

## v0.3.5 (2026-12-30)

Fixes for emails that customers got more than once, and for a desktop app that
left its server running.

### Updating

- **Back up first.** There is a database update (migration): the table of emails
  to send gets two new columns. It runs by itself at the first start.
- **Docker: stop the old version with more time, this once.** It allows only 10
  seconds, which can cut off an email that is being sent. For the backup, stop
  it with `docker compose stop -t 60`. Then, in place of
  `docker compose up -d --build`, run `docker compose build`,
  `docker compose stop -t 60` and `docker compose up -d`.
- **If you use a `compose.yaml` or `penciled.service` of your own,** give penciled
  60 seconds to stop in it. The guide's **Updating** page has the lines, under
  **If you installed v0.3.4 or earlier**.
- **Never start an older version on updated data.** To go back, restore the
  backup from before the update first.
- Pressing **Retry** beside an email that an older version had queued can send it
  to the customer again, because older versions did not note who already had it.
- **Linux desktop app:** on Ubuntu 24.04 or Debian 13, use the `.deb` package. The
  AppImage does not start there. It needs Ubuntu 26.04 or newer.

### Fixed

- **The desktop app no longer leaves its server running (#146).** After a force
  quit or a crash, the app's server went on by itself, and the next start ran a
  second one on the same appointments. Customers could then get an email twice,
  and a backup made at that moment could be damaged. Now the server stops when
  the app is gone, and the app stops one that an older version left.
- **An email is no longer sent twice when you quit the desktop app while it is
  being sent (#148).** The app cut its server off. Now the server finishes the
  email first, and the app does not wait for it.
- A mail server that takes an email but never answers no longer gets it again
  within seconds, without end. Penciled gives it 30 seconds, notes a failed try,
  and tries again after its usual pauses, five times at most.
- **The customer no longer gets the same email up to five times when the mail
  server refuses your own address (#150),** and you no longer get your copy again
  when it refuses the customer's. Each new try sends only what has not gone out.
  A refused address is listed under **Delivery** at once, not after five tries.
- Docker and systemd now give penciled 60 seconds to stop, so that an update or
  a restart does not cut an email that is being sent.
- Opening the desktop app twice no longer runs two servers. The second window
  says that Penciled is already open.
- `penciled serve` refuses to start on a data folder that another server is
  using. Every other command works beside a running server, as before.

## v0.3.4 (2026-12-30)

No steps beyond the usual update.

### Fixed

- **The desktop app opens the admin when you start it again (#135).** After the
  first start, it opened your booking page, with no way to the admin. The
  Workspace menu now has **Open Admin** and **Open Booking Page**.

### Documentation

- The guide now has a page for each job in the admin, one on what your customers
  see, and one on putting booking on your own website.
- Installing, putting penciled on the internet, backing up and updating each have
  their own page, including how to restore a backup and how to go back to an
  older version.
- New pages for when something is wrong and for the commands, clearer steps for
  Google Calendar and the desktop app, and new pictures.

### Added

- The desktop installers come with a checksums file, so you can check that a
  download arrived complete.

## v0.3.3 (2026-12-29)

Fixes only, and no setting changes. There is a database update (migration): the
first start of this version adds one column for webhook deliveries by itself.
Back up first, as before any update. Going back to v0.3.2 is safe: stop the
server, start the old version on the same data, and nothing needs restoring.

### Fixed

- **The desktop app's local workspace starts on Windows.** Penciled could not
  open its database when the data folder was on a lettered drive such as C:, so
  the local workspace never started. Now it does.
- **Retry and Retry all leave webhooks already being sent alone (#106).**
  Pressing Retry no longer sends a second request while the first is in
  progress. If penciled stops during a send, it retries after about a minute
  with the same `webhook-id`.
- The Delivery page explains when a webhook may still be sending. After a
  large clock correction, you can retry even an interrupted first send.
  If penciled stopped during a send and sending is then paused, the page can
  keep saying the webhook may be in the middle of a send. Retry can still
  queue it, and the notice clears when sending resumes. After a crash a
  webhook can still arrive twice, so receivers should drop a repeated
  `webhook-id`.
- The admin explains save and sign-in failures, who can read a private note
  and what happened to each email and calendar update. Booking pages distinguish
  queued email from sent email and explain when to save the booking link.
  If a service is removed, customers see "Appointment" and cancellation
  emails leave out the broken "Book again" link.
- When a service's questions change while a customer is filling in the form,
  the page asks them to reload it instead of showing an internal field name.
  The calendar file from the booking page now labels its link "View booking".
- The schedules and Book anyway list identify appointments whose service
  was removed. Calendar updates for those appointments use the business
  time zone. The day schedule uses the same travel labels as the forms.
  The delivery and appointment pages use the same email names and reminder
  times. Reminder and webhook statuses now start with a capital letter.

### Documentation

- The install guide lists the desktop downloads for Windows, macOS and
  Linux. The dashboard and phone screenshots show the current navigation.

### Changed

- **The desktop app looks for its server only where its installer puts it
  (#111).** It no longer searches other folders.

## v0.3.2 (2026-12-29)

Fixes only. Before updating, check two things below: whether your Docker `.env`
sets `PENCILED_RESTORE`, and whether your backups include your logo.

### Fixed

- **A mistake in a settings file no longer opens late cancelling (#93).** An
  error in `config.toml` or a service's file used to switch off that service's
  change cutoff. Now, on the customer's own link:
  - Cancelling works when the service has no cutoff or the cutoff has not been
    reached, even while other settings have an error.
  - At or inside the cutoff, cancelling and rescheduling are refused.
  - When that service's cutoff itself cannot be read, both are refused and the
    page tells the customer to contact the business.
  - Rescheduling also needs `config.toml` and the service's file to be free of
    errors.
- **A visit marked done no longer offers changes (#93).** The customer's page
  no longer shows Cancel and Reschedule for it.
- **Restoring with Docker can start with sending paused (#92).**
  `PENCILED_RESTORE` now reaches the container. If your `.env` already sets
  it, it takes effect at this update and pauses mail, webhooks and calendar
  changes at every start; remove it unless you are restoring.
- **Backups keep your logo (#92).** The backup command in the install guide
  left out `data/brand`, where your logo is. It now copies it and makes a new
  folder each time. Backups made with the old command have no logo: add
  `data/brand` to them, and use the new command from now on.
- **The admin shows failures it used to hide (#94).** The dashboard reports
  failed calendar writes and webhooks when email is off too. Removing a
  calendar says so when its saved password or sign-in could not be deleted.
  Closing a day says so when the appointments on it could not be checked.
  A crew left in a page's address no longer hides appointments where there is
  no crew filter to show it.
- **Calendar feeds, CalDAV and webhooks cannot reach Teredo or site-local
  addresses (#95).** These IPv6 ranges (`2001::/32` and `fec0::/10`) can lead
  into a private network, so they are now refused like other private addresses.
- **The desktop app checks saved servers more strictly (#95).** It refuses
  addresses written to look like something else. A saved server whose address
  it no longer accepts is kept and marked, so you can edit or remove it. If it
  was the one in use, the app waits for you to choose instead of starting the
  local workspace. It also says when it could not remove a server.
- **Contact details on the customer pages are 14px (#93).** They were 16px by
  mistake.

## v0.3.1 (2026-12-24)

### Fixed

- **Only the side that dials gets a Call button (#86).** For "We call you" the
  customer's confirmation page and emails no longer offer a button that dials
  the customer's own number, and for "You call us" the owner's emails no longer
  offer one to the business's own. The number is still there as text.

## v0.3.0 (2026-12-22)

penciled is now a booking app for small businesses and freelancers. Visits to
a customer's address are one way to meet, not the default.

### Highlights

- **How you meet (#60, #68).** Each service lists the ways it meets: at the
  customer's address, at your office, we call you, you call us, a video link,
  a Google Meet made for each booking, or other. With more than one, the
  customer picks. Links and phone numbers are shown only after booking, on
  the confirmation page, in every email, the `.ics` file, calendar events, the
  API, MCP and webhooks.
- **Small-business mode (#65).** `[business] mode = meetings | visits | both`.
  Setup asks how you meet customers and creates a 30-minute call or a visit
  service to match. Meetings mode hides crews, service area, travel and job
  status. The admin uses plain words (Appointments, Customer, Services,
  Schedule) and new navigation: Today, Appointments, Services, Calendars &
  email, Settings. "Close this day" on the schedule.
- **Find and manage customers (#69).** Search on Appointments, customer
  history with Book again, editing customer details, and private notes that
  never leave the admin.
- **Week view and CSV export (#70).**
- **Emails that reach you (#71).** Reply-To and a contact footer on customer
  emails, your brand color and logo in emails, an optional cancellation reason,
  a Book again link, and embeds that resize to fit your page.
- **Admin forms (#67).** Plain errors next to the field, durations as a number
  and unit, 12-hour times, confirm steps for destructive actions, an "Email
  and calendar delivery" page with Retry, and archiving services.
- **Booking pages (#66).** The visitor's own time zone with friendly names,
  "1 hr 30 min" lengths, 44px tap targets on phones, no inline styles.

### Fixed

- Restore protection no longer pauses sending after a desktop launch or a port
  change; owners can resume from the admin, and the desktop app fills in the
  setup code (#61).
- Crew rules apply on reassign and to arrival windows, crew and service hours
  intersect, `daily_cap` counts across crews, and US national holidays can be
  closed (#62).
- "On the way" and "Done" are for visits on the appointment's own day, wait two
  minutes so they can be undone, and reset on reschedule. Owners can "Book
  anyway" outside the usual rules (#63).
- One outbound address guard for feeds, CalDAV and webhooks (Tailscale
  addresses allowed in local mode), CalDAV credentials scoped to their host,
  orphaned calendar writes abandoned, and email fixes (#64).

### Also added

- **Multi-crew support (#43).** Optional `[[crews]]` in `config.toml` (and
  **Settings → Crews** at `/admin/crews`) let a small shop run two or more
  trucks or technicians under one owner login, each with optional per-crew
  calendar bindings, weekly hours, and date overrides, plus optional `crews`
  filtering per event type. Slots stay open whenever at least one eligible crew
  is free, bookings assign an available crew inside the booking transaction
  without double-booking any crew, `/admin/day` and `/admin/bookings` add crew
  filters, grouped crew day sheets and crew reassignment when 2+ crews exist,
  and `/api/v1`, `/mcp` and `penciled day --crew` expose `crew_slug`. Single-crew
  installs keep zero crew chrome.
- **Simple job-status emails ("On the way" and "Done") (#43).** Confirmed
  bookings on `/admin/day` and `/admin/bookings/{id}` have one-click
  **On the way** (with optional short ETA note) and **Mark done** actions that
  record `on_the_way_sent_at` / `completed_at` to prevent duplicate sends,
  queue visitor-only emails through the SQLite mail outbox (strictly respecting
  `outbound_paused`), and emit `booking.on_the_way` and `booking.completed`
  Standard Webhooks events.
- **Embed on your own website (#43).** `[embed] allowed_origins` in
  `config.toml` (or **Settings → Brand and embed** in the admin) lists the
  sites that may show the public booking pages in an iframe. Origins are
  checked the same way as `base_url` (scheme and host only). With none set,
  which is the default, every page still sends `frame-ancestors 'none'`; the
  admin, API, MCP and health check never allow framing. `?embed=1` gives a
  chromeless view that stays on through booking and the booking's own page,
  and the admin shows a copy-ready `<iframe>` for each event type.
- **Brand accent color and logo (#43).** `[brand] accent` sets the button
  and selection color on the public pages. It is checked for WCAG 2.2 AA when
  saved: 3:1 against the page and 4.5:1 for button text, with white or dark
  text picked automatically. A color that fails is refused with the ratio it
  reached. Links use a shade that reads at 4.5:1, and dark mode gets a lighter
  shade. `[brand] logo` is a PNG, JPEG or WebP image of at most 256 KB stored
  in `<data>/brand/`. It is checked by its first bytes when uploaded and again
  each time it is served, and SVG is refused.
- **Cancellation cutoff per event type (#43).** `cancel_cutoff = "24h"` in
  `types/<slug>.toml` (**Online changes close** in the admin) stops visitors
  cancelling or rescheduling from their link that close to the start. Their
  page explains why and shows the business phone and email. The owner can
  still change the booking from the admin, the CLI and the API.
  `cancel_cutoff_minutes` appears in the API and MCP event-type shapes and in
  `penciled types --json`. The existing `minimum_notice` and `how_far_ahead`
  keep setting the booking window.
- **Prefill the booking form from a link (#41).** `/<slug>?name=&email=&phone=&postal=`
  fills in the form. Values are trimmed, length-capped and escaped, and they
  are never submitted for the visitor.
