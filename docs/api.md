# API, MCP and webhooks

For programs and AI assistants that work with your appointments. penciled has:

- a REST API at `/api/v1/`;
- an MCP server, for AI assistants, at `/mcp`, or on the same computer with
  `penciled mcp`;
- [webhooks](#outbound-webhooks), which tell another program when something is
  booked or changed;
- [files that describe all this](#agent-discovery-onboarding) to a program that
  finds your address.

All of it is part of `penciled serve`. The API and MCP follow the same rules:
the same permissions, the same checks and the same service area.

## Tokens

Every remote request carries a scoped `pen_v1_` bearer token:

```
Authorization: Bearer pen_v1_...
```

Create and manage tokens in the web admin at `/admin/tokens` or on the server
with the CLI:

```bash
penciled tokens create --name "laptop agent"                  # read only (the default)
penciled tokens create --name "booking bot" --scope read,book
penciled tokens create --name "my scripts" --scope admin --json
```

The token is printed once. penciled keeps only its SHA-256 hash, so a lost
token cannot be shown again: revoke it and make another.

```bash
penciled tokens list            # id, active or revoked, hint, scopes, last used, name
penciled tokens revoke 2        # stops working at once
```

### Scopes

| Scope | Allows |
|---|---|
| `read` | Event types, open slots, bookings (with visitors' names, email, phone and address) and the day sheet |
| `book` | Create, reschedule and cancel bookings. It does not include `read`: give `read,book` to an agent that should look before it books |
| `admin` | Everything, including what later versions add for settings |

Give each agent its own token with the fewest scopes it needs, so you can
see when each was last used and revoke one without breaking the others.

### What a token is not

- It is not your admin password, and the admin's sign-in cookie does not
  open the API. The API never looks at cookies, so a page in your browser
  cannot use it on your behalf.
- It never sees a visitor's cancel or reschedule link. Those secret
  `/b/<token>` links stay with the visitor; API responses leave them out.
- Changes made with a token count as the owner's (`changed_by: owner`), as
  in the CLI: owner limits on visitors (bookings per email, reschedule cap)
  do not apply.

A booking created in the web admin has `changed_by: admin` until someone
moves or cancels it. The field then identifies who made that change.
Slot queries and booking requests honor [days off and custom hours](config.md#override-optional).

## Endpoints

The full description, with every field, is the OpenAPI 3.1 document at
`GET /api/v1/openapi.json` (it needs a token too).

| Method and path | Scope | What it does |
|---|---|---|
| `GET /api/v1/token` | any | The calling token's name and scopes |
| `GET /api/v1/openapi.json` | any | The OpenAPI 3.1 document |
| `GET /api/v1/types` | read | Every event type |
| `GET /api/v1/types/{slug}` | read | One event type |
| `GET /api/v1/types/{slug}/slots?from=&to=&postal_code=` | read | Open slots on the local days `from` to `to` (YYYY-MM-DD in the type's zone; default today and a week on; at most 62 days). For a visit, `postal_code` checks the service area and uses the travel table |
| `GET /api/v1/bookings?status=upcoming\|all` | read | Upcoming confirmed bookings, or every booking |
| `GET /api/v1/bookings/{id}` | read | One booking |
| `POST /api/v1/bookings` | book | Book an open slot (201) |
| `POST /api/v1/bookings/{id}/reschedule` | book | Move to another open slot: `{"start": "..."}`, optionally with a new `"meeting"` (and `"phone"` for `we_call`) |
| `POST /api/v1/bookings/{id}/cancel` | book | Cancel; cancelling again answers the same booking |
| `GET /api/v1/day?date=&crew=` | read | The day sheet: jobs in order with travel (optional `crew` filter in multi-crew setups) |

Times are RFC 3339 and come back in UTC. Bodies are JSON; an unknown field
is an error, so a misspelt name is not silently dropped.

An event type carries `minimum_notice_minutes` (the earliest a slot can be
booked from now), `how_far_ahead_days` (the booking window) and
`cancel_cutoff_minutes` (how long before the start a visitor can no longer
cancel or reschedule from their own link; `0` means until it starts). The
cutoff binds visitors only: a token's reschedule and cancel are the owner's,
like the admin's, and still work inside it. The MCP `list_event_types` tool
returns the same fields.

### Booking

```bash
curl -s -H "Authorization: Bearer $PENCILED_TOKEN" \
  "https://book.example.com/api/v1/types/intro-call/slots?from=2027-03-12&to=2027-03-12"

curl -s -X POST -H "Authorization: Bearer $PENCILED_TOKEN" \
  -H "Content-Type: application/json" -H "Idempotency-Key: 7f9c2a" \
  --data '{"event_type":"intro-call","start":"2027-03-12T14:00:00Z",
           "name":"Ann Avery","email":"ann@example.com"}' \
  https://book.example.com/api/v1/bookings
```

`start` must be one of the starts the slots call lists. A visit type
(`needs_address: true`) also needs `phone`, `street`, `city` and
`postal_code`. In multi-crew setups, bookings carry `crew_slug` (and
`POST /api/v1/bookings` / MCP `create_booking` accept an optional `crew_slug`),
and job-status updates expose `on_the_way_sent_at` and `completed_at` on
booking responses and emit `booking.on_the_way` / `booking.completed` Standard
Webhooks events. Those two events wait 2 minutes so the owner can undo the
status, and are skipped if the booking was cancelled, moved or undone first. Booking takes the same single transaction as the booking page,
so two requests for the last place cannot both win. Mail and calendar
write-back follow as for any booking.

**Meeting methods.** An event type lists the `meetings` it offers, by key
(`address`, `office`, `we_call`, `you_call`, `video`, `google_meet`, `other`);
always present, maybe empty. When it lists more than one, the create body names
one in `"meeting"`; `we_call` also needs `phone`. A missing or unknown method
is `422 invalid_field` with `field` set to `meeting`. Every booking with a
method comes back with a `meeting` object:

```json
"meeting": {"method": "video", "label": "Video call",
            "url": "https://zoom.us/j/1234567890", "note": "The room opens five minutes early."}
```

`url` is the join link (`video`, and `google_meet` once Google has made it),
`phone` the number to dial (the owner's for
`you_call`, the customer's for `we_call`), `address` the office (`office`) or
the customer's address (`address`), and `note` the owner's instructions or
the text of `other`. A booking whose service has no methods has no `meeting`.
The MCP `create_booking` and `reschedule_booking` tools take the same
`meeting` and `phone`.

**Questions and reminders.** An event type lists its intake `questions`
(`id`, `label`, `kind` of `text`, `choice` or `checkbox`, `required`, and
`options` for a choice) and its `reminder_minutes`; both are always present,
maybe empty. Answer the questions in the create body as `answers`, keyed by
question id:

```json
{"event_type":"service-visit","start":"2027-03-12T13:00:00Z", "...": "...",
 "answers":{"gate-code":"4321","pets":"Dog","terms":"yes"}}
```

A required question must be answered (a required checkbox must be `yes`), a
text answer is one line of at most 500 characters, a choice must be one of
its options, and a checkbox is `yes` or `no` (empty is `no`). A bad answer, or
an id the type does not have, is `422 invalid_field` with `field` set to
`answers.<id>`. Every booking comes back with `answers`: a list of `id`,
`label` (as asked when it was booked), `kind` and `value`. Answers are never
sent in webhooks. Reminder emails are queued and sent by the server; there is
nothing to call.

**Private notes.** The owner's private note on a booking comes back as
`private_note` only to a token with the `admin` scope, and only when the
booking has one. A `read` or `book` token, the MCP read tools of such a
token, and webhooks never carry it.

**Idempotency-Key.** Send any string (up to 255 characters) that is unique
to the booking you mean to make. If the connection drops and you send the
same request again with the same key from the same token, you get the first
booking back and nothing more is booked. Keys from different tokens never
match each other.

## Errors

Errors are [RFC 9457](https://www.rfc-editor.org/rfc/rfc9457)
`application/problem+json`. Act on `code`; `detail` is for people.

```json
{"type":"about:blank","title":"Conflict","status":409,
 "detail":"that start is not an open slot (any more)","code":"slot_taken"}
```

| Status | `code` | Meaning |
|---|---|---|
| 400 | `bad_request` | The body is not one JSON object, has an unknown field, or is over 64 KiB |
| 401 | `unauthorized` | No token, or not a valid, unrevoked one |
| 403 | `insufficient_scope` | The token lacks the scope (named in `detail` and `WWW-Authenticate`) |
| 404 | `not_found` | No such event type, booking or endpoint |
| 405 | `method_not_allowed` | The path exists for other methods (see `Allow`) |
| 409 | `slot_taken` | The start is not an open slot (any more) |
| 409 | `booking_ended` | The booking has already ended |
| 415 | `bad_request` | The body is not `application/json` |
| 422 | `invalid_field` | A field is missing or wrong; `field` names it |
| 422 | `outside_area` | A visit's postal code is outside your service area; `detail` is your message |
| 503 | `unavailable` | A calendar has never been read, so nothing can be offered or booked (as on the booking page) |
| 500 | `internal` | Something failed on the server; the cause is in penciled's log |

## Agent discovery & onboarding

- `GET /llms.txt` (`text/plain`) and `GET /.well-known/penciled.json` (`application/json`)
  are public. They describe penciled's endpoints, how to sign in with a token,
  the scopes and how to reach MCP. They never include your contact details,
  customers' names, bookings or tokens. Set `agent_discovery = false`
  under `[server]` in `config.toml` or `PENCILED_AGENT_DISCOVERY=false` to
  disable both (returns `404`).
- `GET /api/skill.md` (`text/markdown`, `Cache-Control: no-store`) requires a
  valid `Authorization: Bearer pen_v1_...` token (never cookies) and returns
  copy-paste MCP setup instructions for Claude Code, Codex, Antigravity,
  Cursor, and generic MCP clients.

## MCP server (`POST /mcp` & `penciled mcp`)

penciled implements MCP over both **Streamable HTTP** (`POST /mcp` with
`Authorization: Bearer pen_v1_...`) and **local stdio** (`penciled mcp [--scope read,book,admin]`):

- **Tools** (the same actions as `/api/v1`, with MCP `readOnlyHint`,
  `destructiveHint`, `idempotentHint`, and `openWorldHint: false` annotations):
  `get_token`, `list_event_types`, `get_event_type`, `list_slots`,
  `list_bookings`, `get_booking`, `get_day_sheet`, `create_booking` (with
  `idempotency_key`), `reschedule_booking`, and `cancel_booking`.
- **Resources** (read-only, require `read` scope): `penciled://types`,
  `penciled://day/today` (and `penciled://day/{date}`), and
  `penciled://bookings/upcoming`.
- **Prompts**: `daily_briefing`, `book_appointment`, and `reschedule_or_cancel`.

## Running it on the internet

The API is only as private as its tokens. Serve penciled over HTTPS (see
[Put it on the internet](on-the-internet.md)) so tokens and visitors' details are never sent in
the clear, and keep tokens out of shared files and chat logs. Responses are
sent with `Cache-Control: no-store`.

## Outbound webhooks

Open **Settings → Integrations → Webhooks** at `/admin/webhooks` to add a receiver. Choose
events, copy the endpoint’s `whsec_` signing secret on creation, then use
**Send test** to queue a signed `webhook.test` with empty data. Refresh the
page to inspect the ten most recent deliveries, attempt counts and HTTP
results. Each receiver has its own key and retry schedule.

Every POST contains a JSON object like this one.

```json
{
  "id": "msg_QS4DJ2CFW4DSBNZBJ6IHECFTUI",
  "type": "booking.created",
  "timestamp": "2027-03-01T12:00:00Z",
  "data": {
    "booking_id": 42,
    "event_type": "intro-call",
    "start": "2027-03-12T14:00:00Z",
    "end": "2027-03-12T14:30:00Z",
    "reschedule_count": 0
  }
}
```

- `booking.created`, `booking.rescheduled` and `booking.canceled` carry the
  booking snapshot shown above. Visitor details, answers to the booking
  questions and management tokens stay private. A reschedule carries the new times.
- A booking with a meeting method also carries `meeting`: its `method` and
  the owner's own details for it, `address` (the office), `phone` (the number
  the customer calls) or `url` (the join link). The customer's phone for
  `we_call` and a visit's address are not sent.
- `booking.updated` fires when the owner changes how an appointment happens
  (its meeting method) or edits the customer's details, without moving it.
  The owner's private note is never sent.
- `booking.reassigned` fires when the owner moves an appointment to another
  crew. It carries the same booking snapshot. The customer is not emailed.
- `calendar.sync_failed` fires once per failed sync run. Its data is
  `{"status":"failed"}`. Source names, URLs, credentials and errors stay local.

### Verify Standard Webhooks 1.0

1. Read `webhook-id`, `webhook-timestamp` (Unix seconds at this attempt)
   and `webhook-signature`. Reject timestamps outside a five-minute window.
2. Remove `whsec_` from the secret and base64-decode the rest. Use those
   bytes as the HMAC-SHA256 key. Sign the ID, a period, the timestamp,
   another period and the exact request body bytes before JSON parsing.
3. Compare `v1,` followed by the standard base64 digest to the signature
   in constant time. After verification, deduplicate by ID per endpoint.

Return a 2xx response within ten seconds. A timeout, transport error or
other status schedules another attempt after 1, 2, 4, 8, 16, 32 and 64
minutes, up to eight attempts. The ID and body stay the same across
subscribers and retries. Delivery is at least once. If penciled stops during
a send, it retries automatically with the same `webhook-id` once the server
is running and sending is enabled, usually within a minute and at most about
six minutes. If a clock correction leaves a longer wait, the owner can use
**Retry** on the Delivery page. Events may arrive out of order.
Only `penciled serve` sends queued events, including those created by CLI
commands. See [configuration](config.md#webhooks) for network and pause rules.
