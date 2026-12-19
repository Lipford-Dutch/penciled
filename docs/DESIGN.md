# penciled: Design

How penciled looks and talks, on the public booking pages, in the owner's
admin, on the day sheet and in the CLI. Status: **active** (2026-12-03);
`internal/web/static/penciled.css` now exists and its `:root` block is the
source of truth for values. Keep this doc for the names, tokens and rules.

Visual direction: **Architectural Ledger / Shop Dispatch**. Cool architectural
paper and graphite surfaces, crisp hairline rules, layered elevation, aligned
tabular numerals and plain-English copy. Built to feel like a dependable trade
dispatch sheet and booking ledger, never a generic marketing template.

## 1. Two audiences

- **Visitors** use the booking pages once, mostly on a phone, with no
  account and no patience. Those pages must be obvious, easy to tap and
  readable by anyone.
- **The owner** uses the admin and the day sheet every day. Those can be
  denser, and the day sheet has to print.

When the two pull apart, the visitor wins on the public pages.

## 2. Principles

- **One binary, no outside calls.** The stylesheet, fonts and icons are
  embedded with `embed.FS`. No CDN, no hosted fonts, no map tiles.
- **Works without JavaScript** (PLAN §3 row 6). Days are links. Slots and
  windows are radio buttons in a form. Script may make it nicer, never
  necessary.
- **Always say whose clock.** Any list of times says which time zone it is
  in. A meeting offers a way to change it; a visit happens at the customer's
  door, so its times stay in the event type's own zone.
- **One color to act on.** `brand` (teal) fills the one primary button and
  marks what the visitor chose.
- **State is a word and an icon, then a color.** Confirmed, cancelled, full,
  outside the service area: each reads without color.
- **Surface hierarchy over card clutter.** Lift the active booking sheet or
  workspace onto `surface-raised` over a cool `surface-canvas`, and separate
  groups with whitespace or `1px` hairlines instead of nested card boxes or
  decorative chips.
- **Files are the truth.** Where the admin shows a setting, it shows the
  file it lives in.
- **The owner's business leads on booking pages.** penciled is named once,
  small, at the foot.
- **Light and dark from day one,** following the system setting.

## 3. Words

- Use: event type, booking, slot (an exact time), arrival window, service
  area, travel time, day sheet, calendar, busy time, owner, visitor.
- A booking is **confirmed** or **cancelled**. Nothing else.
- An arrival window reads "8:00 to 10:00", with "to", never a dash. Say what
  it promises: "We will arrive between 8:00 and 10:00."
- Dates are absolute. For visitors, spelled out: "Thursday, December 10,
  2026". In the admin, the CLI and `--json`: `2026-12-10`. Never "tomorrow"
  or "in 3 days".
- Under every list of times: "Times are shown in America/New_York."
- Speak to the visitor as "you" and for the business as "we". Sentence case
  for all headings, buttons, UI labels and table headers (no tracked-out
  `ALL CAPS` micro-labels). No exclamation marks.
- Outside the service area is not an error. Show the message the owner
  wrote, calmly: "We do not travel to 32159 yet. Call us on 555 0142."
- A real error says what to do next: "That window was just taken. Pick
  another one below."
- Ask for no more than the booking needs: name, email, and for a visit the
  phone number, street address, city and postal code.

## 4. Color and surface elevation

A layered cool architectural-paper palette in light mode and graphite surfaces
in dark mode, paired with the teal brand accent so the existing logo sheet
stays cohesive. Interactive states use explicit hover and active tokens rather
than `filter: brightness()`.

WCAG AA contrast verified 2026-12-03 in both themes:
- Every foreground text token (`ink`, `ink-muted`, `brand`, `confirmed`,
  `attention`, `danger`) passes `>= 4.5:1` on `surface-canvas`,
  `surface-raised` and `surface-subtle` (minimum `5.38:1` light, `5.75:1`
  dark).
- `ink` and `ink-muted` pass `>= 4.5:1` on `surface-muted` and every semantic
  tint (minimum `5.42:1`).
- Every state color passes `>= 4.5:1` on its own `-tint` (minimum `5.29:1`
  light, `5.48:1` dark), and `on-brand` / `on-danger` pass `>= 6.15:1` on all
  button fills including hover and active states.
- `line-strong` passes `>= 3.0:1` on `surface-raised` (`3.69:1` light,
  `3.73:1` dark), `surface-canvas` (`3.41:1` light, `4.04:1` dark) and
  `surface-subtle` (`3.23:1` light, `3.42:1` dark).

| Token | Light | Dark | Use |
|---|---|---|---|
| `surface-canvas` | `#f4f6f8` | `#0f1113` | Page background |
| `surface-raised` | `#ffffff` | `#171a1d` | Elevated booking sheet, cards, inputs |
| `surface-subtle` | `#edf0f3` | `#1e2226` | Admin header, table headers, recessed notices |
| `surface-muted` | `#e3e7ec` | `#282d32` | Cancelled and disabled fills |
| `line` | `#d8dde3` | `#2b3137` | Structural container hairlines, dividers. Decorative only |
| `line-strong` | `#7d8690` | `#6c757f` | Input, button and slot borders; travel line |
| `ink` | `#14181c` | `#edf0f2` | Primary text |
| `ink-muted` | `#525b66` | `#9ba4ae` | Facts, hints, days with no openings |
| `brand` | `#0c6b7d` | `#5cc8dc` | Primary button, links, chosen day and slot, focus |
| `brand-hover` | `#095867` | `#7ad4e4` | Primary button hover |
| `brand-active` | `#074754` | `#47b7cc` | Primary button active/pressed |
| `on-brand` | `#ffffff` | `#06262d` | Text on a brand fill |
| `brand-tint` | `#e0f1f4` | `#133842` | Day with openings; slot hover |
| `brand-text` | `brand` | `brand` | Links and focus rings; an owner's light accent sets a darker shade |
| `confirmed` | `#2a6936` | `#6fcf87` | Confirmed booking |
| `confirmed-tint` | `#e3f3e6` | `#183322` | Confirmed notice and indicator tint |
| `attention` | `#855600` | `#e8b34a` | Outside service area, calendar to reconnect, few spots left |
| `attention-tint` | `#fdf1d6` | `#382a0e` | Attention notice |
| `danger` | `#b42318` | `#f97066` | Field errors, failed actions, cancel and delete buttons |
| `danger-hover` | `#961c13` | `#fa8a82` | Danger button hover |
| `on-danger` | `#ffffff` | `#2a0b08` | Text on a danger fill |
| `danger-tint` | `#fde6e4` | `#3b1d1a` | Error notice |

### Elevation shadows

Light mode uses quiet architectural shadows alongside `1px solid var(--line)`.
Dark mode relies on surface lightness steps and `1px` hairlines with no drop
shadow.

| Token | Light | Dark | Use |
|---|---|---|---|
| `shadow-sheet` | `0 1px 2px rgb(20 24 28 / 0.05), 0 8px 24px -12px rgb(20 24 28 / 0.12)` | `inset 0 1px 0 rgb(255 255 255 / 0.04)` | Main booking sheet, event list sheet, sign-in and setup sheets |
| `shadow-card` | `0 1px 2px rgb(20 24 28 / 0.04)` | `none` | Day sheet jobs, admin cards, data table containers |

A cancelled booking is muted and struck through, not red: nothing went wrong.

## 5. Type

**Atkinson Hyperlegible Next** (SIL Open Font License, designed for low-vision
readers) is the single font family on all public booking pages. Set
`font-variant-numeric: tabular-nums` on every clock time, arrival window,
calendar day number and travel duration so digits align cleanly without
loading a second font.

**Do not load `Atkinson Hyperlegible Mono` on public booking pages.** Reserve
`Atkinson Hyperlegible Mono` strictly for admin file paths
(`types/service-visit.toml`), config filenames and technical tokens inside the
admin.

Follow a **strict 3-size body scale** (`--text-body`, `--text-sm`, `--text-xs`)
plus the architectural `<h1>` display scale and `<h2>` section title.
Differentiate `<h3>`, month names, slot legends, buttons and nav items via
weight (`500`, `600`, `650`) and color — never invent intermediate `15px` or
`17px` one-off sizes.

| Token / Role | Family | Size / line | Weight | Tracking | Use |
|---|---|---|---|---|---|
| `display` (`h1`) | Sans | `clamp(1.75rem, 3vw, 2.25rem)` / `1.15` | `650` | `-0.025em` | Event type name, "You are booked", day sheet date |
| `title` (`h2`) | Sans | `20px` / `26px` (`1.25rem`) | `650` | `-0.015em` | Page sections |
| `--text-body` | Sans | `16px` / `24px` (`1rem`) | `400` / `600` / `650` | `0` | Body prose, inputs (`400`), `h3` / month name / slot legends / card titles (`650`), primary buttons (`600`), clock times & windows (`500`–`600`, `tabular-nums`) |
| `--text-sm` | Sans | `14px` / `20px` (`0.875rem`) | `400` / `500` / `600` | `0` | Facts, hints, admin table cells (`400`), admin nav & secondary buttons (`500`), calendar day numbers (`500`–`600`, `tabular-nums`) |
| `--text-xs` | Sans | `13px` / `18px` (`0.8125rem`) | `500` / `600` | `0` | Field labels (`500`), weekday headers (`500`), table headers (`600`), admin file paths (`Mono`, `400`) |

Rules:
- Body and inputs stay at `16px` so mobile browsers never zoom into a field.
- Never render text smaller than `13px` (`0.8125rem`).
- Cap body prose and descriptions at `max-width: 65ch`.
- Keep all body paragraphs and lists at the same `--text-body` scale.

## 6. Space, shape and motion

4px base. Use only these steps.

| Token | Value | Use |
|---|---|---|
| `space-1` | `4px` | Between calendar days; icon to label |
| `space-2` | `8px` | Between slots; inside notices |
| `space-3` | `12px` | Input padding; table cells |
| `space-4` | `16px` | Card padding; between fields; phone side margins |
| `space-5` | `20px` | Compact sheet padding; card group breathing room |
| `space-6` | `24px` | Between sections; desktop rail/stage padding |
| `space-8` | `32px` | Desktop sheet padding; page top and bottom margin |
| `radius-sm` | `4px` | Compact status indicators, print checkboxes |
| `radius-md` | `8px` | Buttons, inputs, calendar days, slots, notices |
| `radius-lg` | `12px` | Elevated booking sheet, cards, tables, day sheet jobs |

### Motion

Keep interactions crisp and immediate. Name explicit CSS properties on every
transition (never `transition: all`) and disable motion under
`@media (prefers-reduced-motion: reduce)`.

| Token | Value | Use |
|---|---|---|
| `ease-out` | `cubic-bezier(0.22, 1, 0.36, 1)` | All interactive state transitions |
| `duration-fast` | `150ms` | Hover and active color, border and background changes |
| `duration-base` | `200ms` | Selection fills, disclosure and confirmation panels |

**Tap targets:** on the public pages every button, input, calendar day and
slot is at least `44px` tall. The admin may use `34px` buttons.

## 7. Patterns (firm up as each milestone builds them)

### Public booking pages

- **Event list (`GET /`, M3):** A clean centered `surface-raised` sheet
  (`max-width: 680px`) on `surface-canvas` with `shadow-sheet` and a `1px`
  `line` border. The owner's business header sits at the top with no marketing
  hero or decorative badges. Event types render as a scannable vertical list
  separated by `1px` hairline dividers (with a quiet hover surface shift),
  each showing the event name, one line of facts with icons (window or length,
  place) and the owner's brief sentence.
- **Two-pane Booking Sheet (`GET /<type>`, M3):**
  - On desktop (`>= 820px`), a `max-width: 920px` elevated `surface-raised`
    sheet on `surface-canvas` with `shadow-sheet` and `1px solid var(--line)`,
    split by a `1px` vertical hairline:
    - **Left rail (`300px`):** the owner's business name (quiet, `--text-sm`),
      the event type name in `display` (`<h1>`), its facts with icons (window
      or length, place, time on site), the owner's brief description
      (`max-width: 65ch`), and a locked-in selection summary (chosen date,
      window or slot, time zone and checked postal code when applicable) once
      picked.
    - **Right stage (`1fr`):** the active step in linear order — upfront
      postal-code check (for visit-type events with a service area), then
      month calendar and arrival windows or exact slots, then the visitor
      details form.
  - Below `820px`, collapses cleanly to a single column with the event header
    above the active stage and `space-4` side margins.
- **Upfront postal-code check (M6):** For visit-type events that define a
  service area, place a lightweight postal-code check at the top of the right
  stage before picking a time (one input and a "Check" button in a plain form
  that works without JS). If the postal code is in the service area, show a
  brief confirmation and carry it through to pre-fill the booking form. If
  outside the service area, immediately show the owner's calm `attention-tint`
  notice with the `ban` icon and phone number (as a tappable `tel:` link if
  present).
- **Day picker and no-JS mobile anchor jumps (M3):** A month grid, Monday
  first unless the owner's locale says otherwise. Only months inside the
  booking horizon are offered.
  - A day with openings is `brand-tint` with bold `ink` (`tabular-nums`) and
    is a link targeting `?day=YYYY-MM-DD#slots` (preserving any checked postal
    code and time zone query params) so tapping a day on a phone jumps
    straight to the slots/windows section without JS.
  - The chosen day is `brand` with `on-brand` text.
  - A day with no openings is `ink-muted` and not a link.
  - Today is marked with a `4px` dot centered below the date number (`brand`
    normally, `on-brand` when selected) — never an inset ring that collides
    with the selected fill or focus ring.
  - Each day tells a screen reader its full date and state: a label on a
    link, hidden text on a day without one. The grid is a labelled group, not
    an ARIA `grid`, since it has no arrow-key navigation.
  - **Empty-month state:** When a month has no openings, show a calm inline
    notice with a direct `"Next available: <date>"` link that jumps straight
    to that month and day.
- **Slots and windows (M1 engine, M3 page):** The `#slots` section opens with
  a compact selected-date header (`"Thursday, December 10, 2026"`). Radio
  buttons are styled as `>= 44px` controls. Exact times form a responsive
  grid; arrival windows stack in a column, each with remaining capacity
  (`"1 spot left"`, `"Full"`). Chosen is a `brand` fill with `on-brand` text.
  Full or taken is dashed, `surface-muted`, `ink-muted`, struck through and
  disabled. The time zone line sits directly underneath, with a switcher for
  meetings.
- **Booking form (M3, address in M6):** Summary of what was chosen (in the
  left rail on desktop and directly above the form on mobile); then name,
  email, and for a visit phone number, street address and city (the postal
  code is the one checked at the top of the stage, and checking another keeps
  what was typed), each with the right `autocomplete`. One
  full-width primary button: `"Confirm booking"`.
- **Errors:** A form sent back starts with a `danger-tint` summary that takes
  focus and links to each field at fault, and the page `<title>` starts
  `"Error: "`. Each field repeats its message underneath.
- **Confirmation and booking management (`GET /b/<token>`, M3):**
  - Confirmed view: `"You are booked"` with the `confirmed` icon, the summary
    restated as a promise, `"Add to calendar"` (the `.ics` file) and quiet
    Reschedule and Cancel actions. The same page serves the links in the mail.
    It says `"We've emailed…"` only when mail was sent or queued, and otherwise
    `"Save this page"`.
  - **Past view:** once the booking is over, `"This booking has passed"` and
    the summary, with nothing to change.
  - **Cancel safeguard:** Never cancel in one click. Choosing `"Cancel
    booking"` opens a confirmation step that restates the appointment and
    requires an explicit `"Confirm cancellation"` submit (`danger` button)
    beside a `"Keep booking"` link.
  - **Reschedule comparison:** Before submitting `"Confirm new time"`, show a
    clear old-time to new-time comparison (previous date and window/slot next
    to the newly selected date and window/slot).
- **Mail (M5):** Plain text first, the same words as the confirmation page,
  absolute dates, the time zone named, the cancel and reschedule links on
  their own lines.

### Admin and day sheet

- **Admin shell and header (M7):**
  - Desktop: a single-line `.admin-header` on `surface-subtle` with a `1px`
    `line` bottom border. The brand wordmark clearly outranks the nav links in
    size and weight. Nav links sit in order: `Day sheet`, `Bookings`,
    `Event types`, `Calendars`, `Mail`, `Settings`. A business name too long
    for the bar is cut short with an ellipsis; Sign out always shows. The
    current section has a `2px` `brand` bottom underline.
  - Narrow (`< 900px`): zero horizontal overflow. Use a compact two-row bar
    (brand and sign-out on top, a horizontally scrollable single-line nav
    strip below) so links stay easy to tap and never wrap into a crowded pile.
  - Every admin view lives inside `.admin-main` (`max-width: 1040px`,
    centered).
- **Day sheet (M6):**
  - Top bar: date in `display` (`<h1>`), compact dispatch summary
    (`4 jobs · 8:00 to 17:00`) and day switcher (`Prev` / `Today` / `Next` /
    `Print`, which only appears where scripts run).
  - Desktop (`>= 640px`): structured timeline per job — left column (`160px`)
    for the arrival window in bold `tabular-nums`, right column for visitor
    name, tappable phone (`tel:`), address (the device's maps app) and email
    (`mailto:`) links, and note.
  - Mobile (`< 640px`): truck-friendly vertical layout where the arrival
    window sits as a `surface-subtle` top band across each job card, followed
    by visitor, `44px` tall phone, address and email links, and note.
  - Notes: a left-accented callout (`3px solid var(--line-strong)` on
    `surface-subtle`) rather than a bordered card nested inside the job card.
  - Between jobs: a dashed hairline with the `route` icon, travel minutes and
    whether they came from the flat buffer or the zone table.
  - **Print (`@media print`):** explicit `@page { margin: 12mm; }`, pure
    `#000` ink on `#fff` background, drop the admin header, day switcher and
    action buttons, keep each job whole (`break-inside: avoid`) and show a
    physical `14px × 14px` print-only completion checkbox beside each job.
- **Event types (M7):** One `surface-raised` card or row each, with its rules
  in a line, its file (`types/service-visit.toml`, Mono with `file-text` icon)
  and public path shown. Do not use decorative `"On"`/`"Off"` rectangular
  chips; show state with a clean semantic status indicator (`8px` colored dot
  + plain word `"Active"` / `"Paused"`) or a real interactive toggle.
- **Bookings (M7):** A dense table inside a `surface-raised` container with a
  `surface-subtle` header row in sentence case. Status cells pair icon, word
  and semantic color. Dates as `2026-12-10`, times in `tabular-nums`.
  Under `640px` each row becomes a card of labelled lines. Cancelling takes the
  same confirmation step as the public page, and new times to reschedule to
  are grouped by date.
- **Calendars (M4, M7):** Each connection says what is read and written and
  when it last synced, as an absolute time. A failed sync is `attention` and
  says plainly what that means for bookings.
- **Sign-in (M7):** Centered `surface-raised` sheet (`max-width: 400px`) on
  `surface-canvas`. Brand wordmark, `"Sign in"` heading, credential field(s),
  one full-width primary `"Sign in"` button and an inline `danger-tint` error
  on failure.
- **First-run setup (M7):** One form in three sections inside a centered
  `surface-raised` sheet (`max-width: 640px`), each naming the file it writes:
  1. **Owner password** — the setup code from the log, and the password.
  2. **Business details** — business name and default time zone.
  3. **First event type** — its name, arrival windows or exact times, length,
     and whether it is a visit.
- **Dashboard checklist:** After setup, the dashboard lists what is left before
  the booking link is shared: mail, a calendar (optional), the public address
  and a test booking. Done items get a `confirmed` checkmark. Mail being off is
  also an `attention` notice for as long as it lasts.
- **Service area and travel zone editor (M6, M7):** Grouped `surface-raised`
  zone cards (zone name, postal code list and remove action, plus `"Add
  zone"`) above a compact symmetric travel-time matrix table (zone × zone
  minutes in `tabular-nums` number inputs, alongside the flat-buffer fallback)
  and the out-of-area message field. Shows the target config file path in
  Mono.

### Shared primitives and icons

- **Focus:** a `3px` `brand` outline (`outline-offset: 2px`) on every
  interactive control, never removed.
- **No decorative clutter:** start sections directly with `<h1>` or `<h2>` (no
  eyebrow kickers), avoid decorative non-interactive chips or badges, and
  never nest bordered cards inside cards.
- **Icons:** Lucide (ISC), embedded as SVG and drawn inline. Fixed meanings:
  `clock` length, `calendar-clock` arrival window, `map-pin` address, `phone`
  telephone, `route` travel time, `globe` time zone, `calendar-check`
  confirmed, `calendar-x` cancelled, `ban` outside the service area,
  `file-text` a settings file, `refresh-cw` sync, `printer` print day sheet.

## 8. CLI output

- The same words as the pages: confirmed, cancelled, arrival window.
- Dates as `2026-12-10`, times as `10:00`, windows as `10:00 to 12:00`, and
  the zone named once per listing.
- Color only when stdout is a terminal, never with `NO_COLOR` or `--json`.
  Use the terminal's own colors (green confirmed, dim cancelled), always
  beside the word.
- `penciled day` prints the day sheet in the same order and with the same
  travel lines as the page.

## 9. Starting penciled.css (M3)

The `:root` block for `internal/web/static/penciled.css`, embedded in the
binary. The component styles in the design system follow it. Load
`Atkinson Hyperlegible Mono` only in the admin stylesheet or admin layout.

```css
:root {
  color-scheme: light dark;

  /* Surfaces */
  --surface-canvas: #f4f6f8;
  --surface-raised: #ffffff;
  --surface-subtle: #edf0f3;
  --surface-muted: #e3e7ec;

  /* Borders & ink */
  --line: #d8dde3;
  --line-strong: #7d8690;
  --ink: #14181c;
  --ink-muted: #525b66;

  /* Brand & semantic states */
  --brand: #0c6b7d;
  --brand-hover: #095867;
  --brand-active: #074754;
  --on-brand: #ffffff;
  --brand-tint: #e0f1f4;

  --confirmed: #2a6936;
  --confirmed-tint: #e3f3e6;
  --attention: #855600;
  --attention-tint: #fdf1d6;
  --danger: #b42318;
  --danger-hover: #961c13;
  --on-danger: #ffffff;
  --danger-tint: #fde6e4;

  /* Elevation */
  --shadow-sheet: 0 1px 2px rgb(20 24 28 / 0.05), 0 8px 24px -12px rgb(20 24 28 / 0.12);
  --shadow-card: 0 1px 2px rgb(20 24 28 / 0.04);

  /* Typography */
  --font-sans: "Atkinson Hyperlegible Next", system-ui, sans-serif;
  --font-mono: "Atkinson Hyperlegible Mono", ui-monospace, monospace; /* Admin file paths & tokens only */

  --text-display: 650 clamp(1.75rem, 3vw, 2.25rem)/1.15 var(--font-sans);
  --text-title: 650 1.25rem/1.3 var(--font-sans);
  --text-body: 400 1rem/1.5 var(--font-sans);
  --text-sm: 400 0.875rem/1.43 var(--font-sans);
  --text-xs: 500 0.8125rem/1.38 var(--font-sans);

  /* Space & shape */
  --space-1: 4px;
  --space-2: 8px;
  --space-3: 12px;
  --space-4: 16px;
  --space-5: 20px;
  --space-6: 24px;
  --space-8: 32px;

  --radius-sm: 4px;
  --radius-md: 8px;
  --radius-lg: 12px;

  /* Motion */
  --ease-out: cubic-bezier(0.22, 1, 0.36, 1);
  --duration-fast: 150ms;
  --duration-base: 200ms;
}

@media (prefers-color-scheme: dark) {
  :root {
    --surface-canvas: #0f1113;
    --surface-raised: #171a1d;
    --surface-subtle: #1e2226;
    --surface-muted: #282d32;

    --line: #2b3137;
    --line-strong: #6c757f;
    --ink: #edf0f2;
    --ink-muted: #9ba4ae;

    --brand: #5cc8dc;
    --brand-hover: #7ad4e4;
    --brand-active: #47b7cc;
    --on-brand: #06262d;
    --brand-tint: #133842;

    --confirmed: #6fcf87;
    --confirmed-tint: #183322;
    --attention: #e8b34a;
    --attention-tint: #382a0e;
    --danger: #f97066;
    --danger-hover: #fa8a82;
    --on-danger: #2a0b08;
    --danger-tint: #3b1d1a;

    --shadow-sheet: inset 0 1px 0 rgb(255 255 255 / 0.04);
    --shadow-card: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  *, *::before, *::after {
    animation-duration: 0.01ms !important;
    animation-iteration-count: 1 !important;
    transition-duration: 0.01ms !important;
    scroll-behavior: auto !important;
  }
}

@font-face {
  font-family: "Atkinson Hyperlegible Next";
  src: url("/static/fonts/AtkinsonHyperlegibleNext-Variable.woff2") format("woff2");
  font-weight: 200 800;
  font-display: swap;
}

/* Load only on admin pages (internal/admin layout), never on public booking pages: */
@font-face {
  font-family: "Atkinson Hyperlegible Mono";
  src: url("/static/fonts/AtkinsonHyperlegibleMono-Variable.woff2") format("woff2");
  font-weight: 200 800;
  font-display: swap;
}
```

## 10. Still open

- Owner accent color and logo: resolved by `[brand]` in `config.toml` (see
  [config.md](config.md#brand-optional)). The accent replaces `brand`,
  `brand-hover`, `brand-active`, `on-brand` and `brand-tint` on the public
  pages only, through `/static/brand.css`. It must stand out from the light
  canvas by 3:1; `on-brand` is white or `#14181c`, whichever reads better, at
  4.5:1 or more; hover and active move away from the text color. A new token,
  `brand-text` (and `brand-text-hover`), is the brand as text, link and focus
  color: penciled's own teal by default, and for an owner's accent the accent
  darkened (dark mode: lightened) just enough to reach 4.5:1 on the canvas.
  The logo sits centered above the page, at most 56px high and 240px wide.
- 12-hour or 24-hour times: resolved by `[business] time_format = "12h" | "24h"`
  (default `"12h"`). Public pages, mail, the day sheet and the admin follow it.
- Whether teal is the accent for good.
