# penciled: Design

How penciled looks and talks, on the public booking pages, in the owner's
admin, on the day sheet and in the CLI. Status: **starter**, written
2026-12-03 before any code exists. Every value here is a proposal. Once
`internal/web/static/penciled.css` exists, its `:root` block is the source of
truth for values; keep this doc for the names and the rules.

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
  in and offers a way to change it.
- **One color to act on.** `brand` (teal) fills the one primary button and
  marks what the visitor chose.
- **State is a word and an icon, then a color.** Confirmed, cancelled, full,
  outside the service area: each reads without color.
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
- Speak to the visitor as "you" and for the business as "we". Sentence case.
  No exclamation marks.
- Outside the service area is not an error. Show the message the owner
  wrote, calmly: "We do not travel to 32159 yet. Call us on 555 0142."
- A real error says what to do next: "That window was just taken. Pick
  another one below."
- Ask for no more than the booking needs: name, email, and for a visit the
  street address and postal code.

## 4. Color

Contrast checked 2026-12-03: every text color passes 4.5:1 on `surface-100`,
`surface-200` and `surface-300` in both themes; each state color passes on
its own tint; `line-strong` passes 3:1 on `surface-100` and `surface-200`.
One exception: `danger` on `brand-tint` in dark is 4.4:1, so never put an
error on a brand tint.

| Token | Light | Dark | Use |
|---|---|---|---|
| `surface-100` | `#faf9f6` | `#141617` | Page, inputs, cards |
| `surface-200` | `#f1f0eb` | `#1c1f20` | Admin header, table headers, neutral notices |
| `surface-300` | `#e5e3dc` | `#272b2c` | Cancelled and off chips |
| `line` | `#dddbd3` | `#313536` | Card edges, dividers. Decorative only |
| `line-strong` | `#86847b` | `#6b7072` | Input, button and slot borders; the travel line |
| `ink` | `#1f2226` | `#eceeed` | Primary text |
| `ink-muted` | `#5b5d60` | `#a2a7a8` | Facts, hints, days with no openings |
| `brand` | `#0c6b7d` | `#5cc8dc` | Primary button, links, the chosen day and slot, focus |
| `on-brand` | `#ffffff` | `#06262d` | Text on a brand fill |
| `brand-tint` | `#dceef1` | `#123a43` | A day with openings; a slot on hover |
| `confirmed` | `#2a6936` | `#6fcf87` | A confirmed booking |
| `confirmed-tint` | `#dcefdd` | `#1c3324` | Confirmed chip and notice |
| `attention` | `#855600` | `#e8b34a` | Outside the service area, a calendar to reconnect, few spots left |
| `attention-tint` | `#fbf0d9` | `#3a2d10` | Attention notice and chip |
| `danger` | `#b42318` | `#f97066` | Field errors, a failed action, cancel and delete buttons |
| `on-danger` | `#ffffff` | `#2a0b08` | Text on a danger fill |
| `danger-tint` | `#fbe4e1` | `#3d1f1b` | Error notice |

A cancelled booking is muted and struck through, not red: nothing went wrong.

## 5. Type

Atkinson Hyperlegible Next for text and Atkinson Hyperlegible Mono for
times, both under the SIL Open Font License and both designed for
low-vision readers. Embed the two variable woff2 files.

| Style | Family | Size / line | Weight | Use |
|---|---|---|---|---|
| `display` | Sans | 28 / 34px | 650 | An event type's name, "You are booked" |
| `title` | Sans | 20 / 26px | 650 | Sections of a page |
| `heading` | Sans | 16 / 22px | 650 | Month name, slot legends, card titles |
| `body` | Sans | 16 / 24px | 400 | Text and inputs |
| `small` | Sans | 14 / 20px | 400 | Facts, hints, admin table cells |
| `label` | Sans | 13 / 18px | 500 | Field labels, weekday names, table headers |
| `time` | Mono | 15 / 20px | 500 | Every clock time, window and day number |

Body and inputs are 16px so phones do not zoom into a field. Every time is
set in `time` so digits line up and none can be misread.

## 6. Space and shape

4px base. Use only these steps.

| Token | Value | Use |
|---|---|---|
| `space-1` | 4px | Between days; icon to label |
| `space-2` | 8px | Between slots; inside notices |
| `space-3` | 12px | Input padding; table cells |
| `space-4` | 16px | Card padding; between fields; phone side margins |
| `space-6` | 24px | Between sections; page top margin |
| `radius-sm` | 4px | Status chips |
| `radius-md` | 8px | Buttons, inputs, days, slots, notices |
| `radius-lg` | 12px | Cards, tables, the summary, a job on the day sheet |

**Tap targets:** on the public pages every button, input, day and slot is at
least 44px tall. The admin may use 34px buttons.

## 7. Patterns (firm up as each milestone builds them)

- **Booking page (M3):** one column, at most 760px. The owner's business
  name small at the top, the event type's name in `display`, then its facts
  on one line with icons (window or length, place, time on site), then the
  owner's sentence or two.
- **Day picker (M3):** a month grid, Monday first unless the owner's locale
  says otherwise. A day with openings is `brand-tint` with bold `ink` and is
  a link; the chosen day is `brand`; a day with none is muted text and not a
  link; today has a thin ring. Each day tells a screen reader its state.
  Only months inside the booking horizon are offered.
- **Slots and windows (M1 engine, M3 page):** radio buttons dressed as
  buttons. Exact times are a grid. Arrival windows are a column, each with
  what is left: "1 spot left", "Full". Chosen is a `brand` fill. Full or
  taken is dashed, muted, struck through and disabled.
- **Booking form (M3, address in M6):** the summary of what was chosen
  above the form; then name, email, and for a visit street address and
  postal code, each with the right `autocomplete`. One full-width primary
  button: "Confirm booking".
- **Outside the service area (M6):** the owner's message on
  `attention-tint` with the `ban` icon, under the postal code. The postal
  code is what is checked.
- **Confirmation (M3):** "You are booked" with the `confirmed` icon, the
  summary restated as a promise, "Add to calendar" (the `.ics` file), and
  quiet Reschedule and Cancel buttons. The same page serves the links in the
  mail.
- **Mail (M5):** plain text first, the same words as the confirmation page,
  absolute dates, the time zone named, the cancel and reschedule links on
  their own lines.
- **Admin header (M7):** Day sheet, Bookings, Event types, Calendars,
  Settings, in that order. The current one has a `brand` underline.
- **Event types (M7):** a card each, with its rules in a line and its file
  (`types/service-visit.toml`) and public path shown. "On" and "Off" chips
  carry the word.
- **Bookings (M7):** a table. Status chips with word and icon. Dates as
  `2026-12-10`, times in `time`.
- **Day sheet (M6):** the date in `display`, then each job as a card: the
  window in bold `time`, the visitor, address, phone and note. Between jobs a
  dashed line with the travel minutes and whether they came from the flat
  buffer or the zone table. It prints: header and buttons drop, each job
  stays whole.
- **Calendars (M4, M7):** each connection says what is read and written and
  when it last synced, as an absolute time. A failed sync is `attention` and
  says what that means for bookings.
- **Focus:** a 3px `brand` ring on every control, never removed.
- **Icons:** Lucide (ISC), embedded as SVG and drawn inline. Fixed meanings:
  `clock` length, `calendar-clock` arrival window, `map-pin` address,
  `route` travel time, `globe` time zone, `calendar-check` confirmed,
  `calendar-x` cancelled, `ban` outside the service area, `file-text` a
  settings file, `refresh-cw` sync.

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
binary. The component styles in the design system follow it.

```css
:root {
  color-scheme: light dark;
  --surface-100: #faf9f6; --surface-200: #f1f0eb; --surface-300: #e5e3dc;
  --line: #dddbd3; --line-strong: #86847b;
  --ink: #1f2226; --ink-muted: #5b5d60;
  --brand: #0c6b7d; --on-brand: #ffffff; --brand-tint: #dceef1;
  --confirmed: #2a6936; --confirmed-tint: #dcefdd;
  --attention: #855600; --attention-tint: #fbf0d9;
  --danger: #b42318; --on-danger: #ffffff; --danger-tint: #fbe4e1;

  --font-sans: "Atkinson Hyperlegible Next", system-ui, sans-serif;
  --font-mono: "Atkinson Hyperlegible Mono", ui-monospace, monospace;

  --type-display: 650 28px/34px var(--font-sans);
  --type-title: 650 20px/26px var(--font-sans);
  --type-heading: 650 16px/22px var(--font-sans);
  --type-body: 400 16px/24px var(--font-sans);
  --type-small: 400 14px/20px var(--font-sans);
  --type-label: 500 13px/18px var(--font-sans);
  --type-time: 500 15px/20px var(--font-mono);

  --space-1: 4px; --space-2: 8px; --space-3: 12px; --space-4: 16px; --space-6: 24px;
  --radius-sm: 4px; --radius-md: 8px; --radius-lg: 12px;
}
@media (prefers-color-scheme: dark) {
  :root {
    --surface-100: #141617; --surface-200: #1c1f20; --surface-300: #272b2c;
    --line: #313536; --line-strong: #6b7072;
    --ink: #eceeed; --ink-muted: #a2a7a8;
    --brand: #5cc8dc; --on-brand: #06262d; --brand-tint: #123a43;
    --confirmed: #6fcf87; --confirmed-tint: #1c3324;
    --attention: #e8b34a; --attention-tint: #3a2d10;
    --danger: #f97066; --on-danger: #2a0b08; --danger-tint: #3d1f1b;
  }
}
@font-face { font-family: "Atkinson Hyperlegible Next"; src: url("/static/fonts/AtkinsonHyperlegibleNext-Variable.woff2") format("woff2"); font-weight: 200 800; font-display: swap; }
@font-face { font-family: "Atkinson Hyperlegible Mono"; src: url("/static/fonts/AtkinsonHyperlegibleMono-Variable.woff2") format("woff2"); font-weight: 200 800; font-display: swap; }
```

## 10. Still open

- Whether an owner can set their own accent color and logo for their booking
  pages. If so, the accent must be checked for contrast when it is set.
- 12-hour or 24-hour times: follow the owner's setting; the examples here
  use both.
- The first-run setup screens (M7).
- Whether teal is the accent for good.
