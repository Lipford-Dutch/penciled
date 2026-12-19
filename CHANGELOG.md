# Changelog

Notable changes to penciled. Releases are tagged `vX.Y.Z` on GitHub.

## Unreleased

### Added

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
