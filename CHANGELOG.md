# Changelog

Notable changes to penciled. Releases are tagged `vX.Y.Z` on GitHub.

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
