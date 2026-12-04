# Running a service business with penciled

This guide is for an owner who visits customers at their address: a plumber,
a cleaner, an HVAC tech, a window fitter. It walks through the settings that
make penciled book visits instead of meetings. Every setting lives in the
data folder's TOML files; [config.md](config.md) is the full reference.

`penciled init ./data` writes a working sample of everything below, so the
quickest start is to run it and edit the sample.

## 1. Make an event type a visit

In `types/<slug>.toml`, offer arrival windows and ask for the address:

```toml
name = "Estimate visit"
kind = "window"          # "8:00 to 10:00" rather than an exact minute
length = "1h"            # time on site
minimum_notice = "24h"
how_far_ahead = "21d"
needs_address = true     # ask for street, city and postal code
travel_buffer = "30m"    # travel kept when the zone table has no answer

[[windows]]
start = "08:00"
end = "10:00"
capacity = 2             # jobs this window can take

[[windows]]
start = "13:00"
end = "15:00"
capacity = 2

[hours]
mon = ["08:00-15:00"]
tue = ["08:00-15:00"]
```

On the booking page a visitor first types their postal code and presses
Check. Only then do they see days and windows, and the booking form arrives
with the postal code filled in. Meetings (types without `needs_address`)
work as before.

## 2. Say where you go

In `config.toml`:

```toml
[service_area]
postal_codes = ["321", "32204"]
outside_message = "We do not travel to that area yet. Call us on 555 0142."
```

`postal_codes` lists whole codes or prefixes: `"321"` covers every code that
starts with 321. A visitor outside the list sees your `outside_message`
calmly, with no calendar, and nothing is booked. Write it as you would say
it on the phone, and include how to reach you. Leave `postal_codes` out to
serve everywhere.

Codes are compared without spaces or hyphens and in capitals, so UK codes
like `SW1A 1AA` and US ZIP+4 codes like `32159-1234` match as you would
expect.

## 3. Tell penciled how far apart your areas are

Group codes into zones and give the minutes between them:

```toml
[[service_area.zones]]
name = "north"
postal_codes = ["3210"]

[[service_area.zones]]
name = "south"
postal_codes = ["3211", "32204"]

[[service_area.travel]]
from = "north"
to = "south"
minutes = 45
```

One travel row covers both directions. Inside one zone travel is 0 minutes
unless you add a row from the zone to itself. Where penciled has no answer (a
code in no zone, or two zones without a row) it keeps the event type's
`travel_buffer`.

penciled never looks anything up on a map: the zones and minutes are yours,
so set them from experience, generously.

### What travel time does to your windows

penciled plans for the worst case. A job booked in the 8:00 to 10:00 window
might start at 9:59, so it is done at 11:00 at the latest (a one-hour job).
With 45 minutes to the next zone, you could reach a customer there at 11:45.
The 10:00 to 12:00 window is still offered to that customer, since 11:45 is
before 12:00. With 90 minutes it is not: 12:30 would be too late. The same
check runs the other way for a job already booked later in the day. Jobs in
the same window do not add travel to each other; the window's capacity
decides how many fit.

Try it from the command line before you go live:

```bash
penciled slots estimate-visit --postal 32110
penciled book estimate-visit 2027-03-12T13:00:00Z --name "Ann Avery" \
  --email ann@example.com --street "1 Main St" --city Northtown --postal 32101
penciled slots estimate-visit --postal 32110   # what is left for a customer in the south zone
```

Without `--postal`, `slots` uses the flat `travel_buffer` and says so.

## 4. Your day sheet

The day sheet lists one day's confirmed jobs in order: window or time,
customer, address, note, and between two visits the travel allowed for and
whether it came from the zone table or the flat buffer.

```bash
penciled day                 # today
penciled day 2027-03-12
penciled day 2027-03-12 --json
```

The same sheet is a page you can open on your phone and print (the print
layout drops the buttons and adds a tick box per job). It lives at a secret
address. Create the secret once:

```bash
mkdir -p ./data/secrets && chmod 700 ./data/secrets
head -c 24 /dev/urandom | base64 | tr '+/' '-_' > ./data/secrets/day_sheet
chmod 600 ./data/secrets/day_sheet
```

and point `config.toml` at it:

```toml
[server]
base_url = "https://book.example.com"
day_sheet_secret_file = "secrets/day_sheet"
```

Then `penciled day --link` prints the address to bookmark. Anyone with the
link can read the day's customers and addresses, so keep it to yourself;
change the secret to revoke an old link. Without a secret, or with a wrong
one, the address answers "Page not found" like any other unknown page. The
web admin (a later release) will move the day sheet behind its sign-in.

## 5. Check and run

```bash
penciled check     # names any file and key that is wrong
penciled serve
```

Confirmation mail, the attached invite and the Google Calendar event all
carry the customer's address, so it shows up in your calendar app's map
link.
