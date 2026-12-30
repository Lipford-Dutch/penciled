# Research notes

Gathered 2026-11-28 by a web-research model working from a written brief, then
spot-checked against primary sources. Treat anything not listed under
"Checked independently" as a lead with a source link, not as established fact:
follow the link before relying on it. Prices, limits and version numbers go stale.

## Checked independently

- `calcom/cal.diy`, `Calnode/calnode`, `olivierlambert/calrs` and `abjelosevic88/pocket-homelab-booking` exist on GitHub and were pushed to in November 2026 (GitHub API). Calnode's own description: a single Go binary with SQLite, a Calendly and Cal.com alternative; created 2026-06-23, 152 stars. calrs: created 2026-03-09, 375 stars.
- HEY Calendar offers a per-calendar ICS feed that is one-way; its help page does not mention CalDAV (help.hey.com article 829, last updated 2026-11-26, fetched).
- Google issues a refresh token that expires in 7 days to a project whose external consent screen is in Testing status, unless only name, email and profile scopes are requested (developers.google.com OAuth 2.0 overview, fetched).
- `basecamp/hey-sdk` and `emersion/go-webdav` exist and are active (GitHub API).

## Not checked

- Licences of Cal.diy, Calnode, calrs and Pocket Booking: GitHub's API reported no detected licence for any of them, so read each licence file before relying on the table below.
- That Cal.com's commercial product went closed source in April 2026.
- Calendly prices and free-tier limits.
- Google scope classifications, the 100-user cap for unverified apps, and the device-flow scope list.
- iCloud CalDAV details, which come partly from community sources.
- Library version numbers and release dates.

---

## Self-hosted scheduling tool — research notes (2026-11-28)

## 1. Existing open-source scheduling tools

### Cal.diy (ex Cal.com open source)
After April 2026, Cal.com’s commercial product is closed source; the self-hostable line is **Cal.diy** ([cal.com/blog/cal-com-goes-closed-source-why](https://cal.com/blog/cal-com-goes-closed-source-why), 2026-04-14; [github.com/calcom/cal.diy](https://github.com/calcom/cal.diy)). **Licence:** MIT ([README](https://github.com/calcom/cal.diy)). **Stack:** Next.js, React, tRPC, Prisma, Tailwind; Daily.co for video. **Self-host:** Node.js ≥18, PostgreSQL ≥13, Yarn; Docker Compose for Postgres ([README](https://github.com/calcom/cal.diy); [cal.com/docs/self-hosting/installation](https://cal.com/docs/self-hosting/installation)). Third-party guides also mention Redis in multi-container setups ([use-apify.com](https://use-apify.com/docs/self-hosted/crm-and-gtm/cal-com), 2026-10-13). **Does well:** full booking engine, calendar sync, app-store style integrations. **Over-built for one person:** monorepo footprint, Postgres (+ often Redis), Teams/Workflows/SSO removed but remaining stack still heavy; README marks it “personal, non-production” / use-at-own-risk.

### Easy!Appointments
**Licence:** GPL-3.0 ([easyappointments.org](https://easyappointments.org/), 2026-11-24; [GitHub](https://github.com/alextselegidis/easyappointments)). **Stack:** PHP 8.2+, Apache/Nginx, MySQL. **Self-host:** web server + MySQL; Docker image available; ~512 MB–2 GB RAM cited by a Railway template ([railway.com](https://railway.com/deploy/easyappointments-app)). **Does well:** multi-staff service booking, Google Calendar + CalDAV sync, simple PHP hosting. **Over-built / mismatch:** LAMP-shaped, oriented to clinics/shops with providers and services rather than a single-binary personal link.

### Lightweight / single-binary peers
| Project | Licence | Stack | Self-host | Fit notes |
| --- | --- | --- | --- | --- |
| **Calnode** ([calnode.com](https://calnode.com/); [github.com/Calnode/calnode](https://github.com/Calnode/calnode)) | Apache-2.0 | Go + SQLite (~20 MB binary) | One binary/container; optional LiveKit for video | Closest shape to the plan; also ships MCP, AI booking, team routing — more than a minimal one-person tool. |
| **calrs** ([cal.rs](https://cal.rs/); [github.com/olivierlambert/calrs](https://github.com/olivierlambert/calrs)) | AGPL-3.0 ([LICENSE](https://raw.githubusercontent.com/olivierlambert/calrs/main/LICENSE)) | Rust + SQLite (Axum, Minijinja) | Binary or Docker; templates beside binary | Mature feature set (CalDAV/Google/M365/Exchange, teams, MCP). AGPL may be a constraint. |
| **Pocket Booking** ([github.com/abjelosevic88/pocket-homelab-booking](https://github.com/abjelosevic88/pocket-homelab-booking)) | MIT | Go + SQLite | One binary / Docker | Very new (few commits); ties into a “Pocket” app family. |

## 2. Calendly: must-have core and pricing

**Core features a replacement must cover** ([calendly.com/help/get-to-know-calendly](https://calendly.com/help/get-to-know-calendly); [calendly.com/features](https://calendly.com/features); [calendly.com/scheduling/availability](https://calendly.com/scheduling/availability)):
- Event types (duration, location/video link, description)
- Working hours / availability rules
- Calendar conflict check + write-back of bookings
- Public booking page / shareable link (timezone-aware)
- Buffers, minimum notice, booking horizon / meeting caps
- Confirmations (and ideally reminders); guest cancel/reschedule

**Free tier** ([calendly.com/pricing](https://calendly.com/pricing/)): always free; **1 event type**, **1 connected calendar**, customize availability, video conferencing, customizable booking page, mobile apps, browser extension. Unlimited one-on-one meetings on that single type.

**Paid (USD, as listed on pricing):** Standard **$10**/seat/mo yearly (**$12** monthly); Teams **$16**/seat/mo yearly (**$20** monthly); Enterprise from **$15k**/yr. Standard adds unlimited event types, multiple calendars (compare table: **6**), payments (Stripe/PayPal), more integrations; Teams adds round-robin and routing. (Checked via Calendly pricing page content and consistent third-party reviews dated Oct–Nov 2026.)

## 3. Google Calendar API (owner’s own OAuth client)

**Scopes for free/busy + create events** ([developers.google.com/workspace/calendar/api/auth](https://developers.google.com/workspace/calendar/api/auth); freebusy.query auth list):
- Read availability: `https://www.googleapis.com/auth/calendar.freebusy` (or `calendar.events.freebusy` / broader readonly)
- Create/edit events: `https://www.googleapis.com/auth/calendar.events` or narrower `calendar.events.owned`

**Sensitive vs restricted:** Scope sensitivity is shown in Cloud Console; Google’s verification docs treat Calendar access as **sensitive** (example: “reading events stored in Google Calendar”) ([developers.google.com/identity/protocols/oauth2/production-readiness/sensitive-scope-verification](https://developers.google.com/identity/protocols/oauth2/production-readiness/sensitive-scope-verification); [support.google.com/cloud/answer/13463073](https://support.google.com/cloud/answer/13463073)). Calendar scopes are **not** in the same “restricted + CASA” class as full Gmail mailbox scopes (Nylas’s provider guide classifies `calendar` / `calendar.events` as Sensitive, Gmail read/modify as Restricted: [developer.nylas.com](https://developer.nylas.com/docs/provider-guides/google/google-verification-security-assessment-guide/)). Exact Console labels for each Calendar string: confirm in the project’s consent-screen UI (Google’s scopes list does not print Sensitive/Restricted next to each Calendar row).

**Testing → 7-day refresh tokens:** Official: External + publishing status **Testing** → refresh token expires in **7 days** (unless only basic profile scopes) ([developers.google.com/identity/protocols/oauth2#expiration](https://developers.google.com/identity/protocols/oauth2#expiration), last updated 2026-11-19). **Avoid:** Publish to **In production**, then re-consent so a new long-lived refresh token is issued. Verification is **not** required for personal use under **100 users**; users see the unverified-app warning and the **100-user cap** remains until verification ([support.google.com/cloud/answer/13464323](https://support.google.com/cloud/answer/13464323); [developers.google.com/identity/protocols/oauth2/production-readiness/overview](https://developers.google.com/identity/protocols/oauth2/production-readiness/overview), 2026-05-22).

**Loopback / device flow:** Loopback redirect remains supported for **Desktop app** clients ([developers.google.com/identity/protocols/oauth2/native-app](https://developers.google.com/identity/protocols/oauth2/native-app); [loopback-migration](https://developers.google.com/identity/protocols/oauth2/resources/loopback-migration) — loopback kept for desktop, deprecated for mobile/Chrome). Device (limited-input) flow is still documented but **Allowed scopes** are only identity + Drive + YouTube — **no Calendar scopes** ([developers.google.com/identity/protocols/oauth2/limited-input-device](https://developers.google.com/identity/protocols/oauth2/limited-input-device), Allowed scopes section, 2026-11-19). For a self-hosted web app, use a **Web application** client with HTTPS redirect; for a CLI setup helper, Desktop + loopback.

## 4. HEY Calendar

**ICS:** Yes — per-calendar read-only ICS feed (“Get an ICS feed”); not two-way sync ([help.hey.com/article/829-share-a-hey-calendar](https://help.hey.com/article/829-share-a-hey-calendar), last updated 2026-11-26).

**CalDAV:** Not verified. No CalDAV endpoint or setup appears in HEY help for sharing/export; searched help.hey.com and product docs.

**API:** Yes — official **HEY SDK** (`github.com/basecamp/hey-sdk`) models HTTP Bearer-auth calendar operations (`Calendars`, `CalendarEvents`, periods, etc.) ([github.com/basecamp/hey-sdk](https://github.com/basecamp/hey-sdk); [hey-cli API coverage](https://github.com/basecamp/hey-cli/blob/main/API-COVERAGE.md)). Suitable for a first-party integration; ICS remains the zero-credential read path.

## 5. Apple iCloud Calendar

**Read/write:** CalDAV with Apple ID email + **app-specific password** (2FA required); up to 25 app-specific passwords; resetting the main password revokes them ([support.apple.com/en-us/102654](https://support.apple.com/en-us/102654), published 2025-10-08).

**Endpoint / discovery:** Start at `https://caldav.icloud.com/` (HTTPS 443); PROPFIND `current-user-principal`, then `calendar-home-set` on the principal; home set lands on a shard host `pXX-caldav.icloud.com/...` ([cli.nylas.com/guides/icloud-caldav-settings](https://cli.nylas.com/guides/icloud-caldav-settings); community CalDAV writeups). No public REST Calendar API from Apple.

**Limitations:** No official CalDAV settings page from Apple (community-documented); Basic auth only with app-specific password; discovery required (do not hard-code shard URLs).

**Private read-only ICS:** Public calendar sharing yields a `webcal://pXX-caldav.icloud.com/published/2/...` URL; use `https://` to fetch ([Ask Different](https://apple.stackexchange.com/questions/484293/what-url-do-i-use-to-connect-to-a-public-calendar-on-icloud)). That is a **public** publish URL, not a private authenticated ICS. Private two-way access is CalDAV.

## 6. Go libraries

| Library | Licence | Latest (pkg.go.dev) | Status |
| --- | --- | --- | --- |
| [github.com/emersion/go-ical](https://pkg.go.dev/github.com/emersion/go-ical) | MIT | Pseudo-version `v0.0.0-20261112170022-…` (2026-11-12) | Active commits, **no semver tags**; fine for ICS parse/emit. Alternative with tags: [arran4/golang-ical](https://pkg.go.dev/github.com/arran4/golang-ical) **v0.3.8** (2026-10-18), Apache-2.0. |
| [github.com/emersion/go-webdav](https://pkg.go.dev/github.com/emersion/go-webdav) | MIT | **v0.7.0** (2025-10-18) | Still the main Go CalDAV client/server; ~13 months since last tagged release — usable but watch for bit-rot; no clearly better-maintained CalDAV-specific replacement found. |
| [modernc.org/sqlite](https://pkg.go.dev/modernc.org/sqlite) | BSD-3-Clause | **v1.63.0** (2026-11-22) | Very active; pure-Go SQLite, fits static single binary. |

## What this means for the plan

- A Go + SQLite single binary still fills a real gap next to Cal.diy (heavy) and Easy!Appointments (PHP/MySQL); Calnode and calrs already occupy that niche — differentiate on licence (prefer MIT/Apache over AGPL), scope (one person / small shop), and “no paid dependency.”
- Ship Calendly-core only: event types, hours, buffers/notice, free/busy + write-back, public link, email/.ics confirmations; defer round-robin, routing forms, payments.
- Google: document owner-created OAuth client; request `calendar.freebusy` + `calendar.events.owned` (or `.events`); require **In production** publishing to avoid 7-day tokens; accept unverified warning + 100-user cap for personal installs; use web redirect or desktop loopback — **not** device flow for Calendar.
- Calendar connectors: Google API first; iCloud via CalDAV + app-specific password; HEY via ICS (busy read) and optionally hey-sdk for write; skip assuming CalDAV for HEY.
- Prefer `modernc.org/sqlite` for the binary; use `go-webdav` for CalDAV with eyes open on release cadence; pick `arran4/golang-ical` or `emersion/go-ical` for ICS.
- Do not depend on Calendly, Google Workspace admin features, or any paid SaaS for the default path — SMTP and user-owned OAuth/CalDAV only.

## Google Calendar: sources for the guide

Read on 2026-12-03. Google changes these pages, so check them if something
here no longer matches what you see.

- Personal mode, its limits and its setup steps; Testing and In production
  status; the 7-day expiry in Testing; the unverified app warning and the
  100-user cap for External apps: *Manage App Audience*,
  <https://support.google.com/cloud/answer/15549945>, and *Get started with
  the Google Auth Platform*, <https://support.google.com/cloud/answer/15544987>
  (section "Quick setup for personal use").
- The 7-day refresh token in Testing status: *Using OAuth 2.0 to Access Google
  APIs*, section "Refresh token expiration",
  <https://developers.google.com/identity/protocols/oauth2> (page last updated
  2026-11-19).
- The unverified app screen, which apps need no verification, and the
  100-new-user cap: *Unverified apps*,
  <https://support.google.com/cloud/answer/7454865>.
- The Desktop app client type, loopback redirect to `127.0.0.1` on a random
  port, PKCE, and that a desktop client secret can't be kept confidential:
  *OAuth 2.0 for Desktop Apps*,
  <https://developers.google.com/identity/protocols/oauth2/native-app> (last
  updated 2026-11-19).
- The Web application client type, exact authorized redirect URI matching
  (`redirect_uri_mismatch`), HTTPS requirement on public hosts and localhost
  exception: *Using OAuth 2.0 for Web Server Applications*,
  <https://developers.google.com/identity/protocols/oauth2/web-server> (checked
  2026-12-03).
- That the device ("limited input") flow allows no Calendar scopes:
  <https://developers.google.com/identity/protocols/oauth2/limited-input-device>,
  section "Allowed scopes" (last updated 2026-11-19).
- The Calendar scopes and their descriptions:
  <https://developers.google.com/workspace/calendar/api/auth> (last updated
  2026-09-03). The scopes each call accepts: the reference pages for
  `events.list`, `events.insert` and `calendarList.list` under
  <https://developers.google.com/workspace/calendar/api/v3/reference>.
- Event ids chosen by the client (lowercase `a`–`v` and `0`–`9`, 5 to 1024
  characters, unique per calendar): the `id` field of the Events resource,
  <https://developers.google.com/workspace/calendar/api/v3/reference/events>.

Confirmed against a real Google account on 2026-12-05 (issue #16): Personal
mode was offered and gave a Desktop app client; `penciled connect google`
signed in with no unverified-app screen and listed the calendars; a busy
event closed its slots and marking it *Free* reopened them; a booking, a
reschedule and a cancellation each showed on the calendar; and removing
penciled at <https://myaccount.google.com/permissions> gave the "sign-in has
expired" state. Google lists the app there under the project's name
(`personal-mode-app` by default), not as "penciled".

Not confirmed:

- Whether Google classes `calendar.events` and
  `calendar.calendarlist.readonly` as *sensitive*. The scope page doesn't say.
  It affects only whether an External app shows the unverified app screen.
  Personal mode shows no such screen either way.
- That Personal mode is offered to every account, or whether Personal mode's
  onboarding flow offers a **Web application** client in addition to **Desktop
  app**. The help pages describe Personal mode without confirming every client
  type available on every account. The run above used a Desktop app client
  and the command line; the **Connect Google Calendar** button in the admin
  (a Web application client) has only been tried against the local fake.
- The exact menu names in the Cloud Console, which Google renames from time
  to time.
