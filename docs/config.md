# Configuration and Event-Type Files

Settings live in TOML files under the data folder (`--data <dir>` > `PENCILED_DATA` > `./data`):

```
<data>/
  config.toml
  types/
    <slug>.toml
```

Run `penciled init <dir>` to create a starter folder, and `penciled check` to validate every file. Unknown keys are rejected so typos are caught early.

## `config.toml`

```toml
[business]
name = "Fixture Plumbing & Heating"
time_zone = "America/New_York"
```

| Key | Required | Description |
|---|---|---|
| `business.name` | yes | Display name for the business or owner. |
| `business.time_zone` | yes | Default IANA time zone (for example `America/New_York`, `Europe/London`, `UTC`). `"Local"` is rejected. |

## `types/<slug>.toml`

The file name without `.toml` is the event type's slug and URL path. It must match `[a-z0-9][a-z0-9-]*`.

| Key | Required | Default | Description |
|---|---|---|---|
| `name` | yes | — | Display name of the event type. |
| `kind` | yes | — | `"exact"` (exact start times) or `"window"` (arrival windows). |
| `length` | yes | — | Job or meeting duration as a Go duration in whole minutes (for example `"30m"`, `"1h"`). Must be `> 0`. |
| `step` | no | `length` | `exact` only. Interval between offered start times in whole minutes (`> 0`). |
| `buffer_before` | no | `"0m"` | Prep time before a booking, in whole minutes (`>= 0`). |
| `buffer_after` | no | `"0m"` | Buffer after a booking, in whole minutes (`>= 0`). |
| `minimum_notice` | no | `"0m"` | Minimum lead time from now before a slot can be booked, in whole minutes (`>= 0`). |
| `how_far_ahead` | yes | — | Booking horizon in whole days, written `"<N>d"` (for example `"21d"`). Must be `> 0`. |
| `daily_cap` | no | `0` | Maximum bookings per local day (`0` = no cap). |
| `time_zone` | no | `business.time_zone` | Optional IANA time zone override for this event type. |
| `enabled` | no | `true` | Set to `false` to pause an event type without deleting its file. |

### `[hours]`

Weekly working hours in local wall-clock time, keyed by `mon`, `tue`, `wed`, `thu`, `fri`, `sat`, `sun`. Each value is a list of `"HH:MM-HH:MM"` ranges (`00:00` to `24:00`, end after start).

```toml
[hours]
mon = ["09:00-12:00", "13:00-17:00"]
fri = ["09:00-12:00"]
```

### `[[windows]]` (`kind = "window"` only)

At least one window is required when `kind = "window"` (and forbidden when `kind = "exact"`).

| Key | Required | Default | Description |
|---|---|---|---|
| `start` | yes | — | Local window start `"HH:MM"`. |
| `end` | yes | — | Local window end `"HH:MM"` (after `start`). |
| `capacity` | yes | — | Number of jobs the window can take (`> 0`). |
| `days` | no | every day with `[hours]` | Optional list of weekdays (`mon`..`sun`) when this window applies. |

```toml
[[windows]]
start = "08:00"
end = "10:00"
capacity = 2
```

## Testing Aid

`penciled slots <type>` accepts `--now <RFC3339>` (for example `--now 2027-03-01T12:00:00Z`) to pin the clock passed to the slot engine for deterministic testing and goldens.
