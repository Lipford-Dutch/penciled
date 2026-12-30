# Going to your customers

This page is for you if you visit customers at their address: a plumber, a
cleaner, a window fitter, a mobile groomer. You set up three things:

1. a service that is a visit, with arrival windows;
2. the area you serve;
3. how long it takes to drive from one part of it to another.

If you do not see these settings, open **Settings → Business** and choose **I
go to them** or **Both** under **How you meet customers**.

## 1. Make a service that is a visit

If you chose **I go to them** at setup, you already have one, called **Estimate
visit**. Open **Services** and press **Edit** beside it. To make another, press
**New service**.

1. For **Scheduling style** choose **Arrival windows**. You then promise to
   arrive between, say, 8:00 and 10:00, not at an exact minute.
2. Set the **Appointment length**: the time you spend at the address.
3. Set **Fallback travel time**, such as 30 minutes. It is kept free between
   two visits when penciled does not know how far apart they are.
4. Under **How you meet**, tick **At your address**.
5. Under **Arrival windows**, give each one a **Start**, an **End** and the
   **Appointments per window**: how many jobs you can take in it. Press **Add
   another window** for more.
6. Fill in **Weekly hours**. A window that does not fit inside them is not
   offered that day, and you get no warning.
7. Press **Save service**.

The other boxes are in [Services](guide/services.md).

## 2. Say where you go

Open **Settings → Business** and find **Service area**.

- **Served postal codes or prefixes**: whole codes, or the start of codes, with
  commas between them. `321, 32204` covers every code that starts with 321, and
  32204. Leave it blank to go anywhere.
- **Outside-area message**: what a customer from outside reads. Write it as you
  would say it on the phone, and say how to reach you: "We do not travel to
  that area yet. Call us on 555 0142."

Press **Save business settings**. You see **Business settings saved.**

To check it, open your booking page, choose the service and type a postal code.
Inside your area you see **We serve 32101. Pick a day and arrival window
below.** Outside it you see your message, and no times.

Spaces, hyphens and small letters do not matter: `sw1a 1aa` is the same as
`SW1A1AA`, and `32159-1234` counts as 32159.

## 3. Say how long the drive is

If all your customers are close together, skip this: the **Fallback travel
time** is used between every two visits.

Otherwise, on the same page:

1. Under **Zones**, press **Add zone** for each part of your area. Give it a
   **Zone name** in small letters without spaces, such as `north`, and its
   **Postal codes or prefixes**, such as `3210`. A code can be in one zone only.
2. Under **Travel table**, press **Add travel row** for each pair of zones.
   Fill in **From zone**, **To zone** and the **Minutes**. One row counts for
   both directions.
3. Press **Save business settings**.

penciled never looks anything up on a map. The minutes are yours, so be
generous.

- Inside one zone, the travel time is 0 unless you add a row from that zone to
  itself. Add one if a zone is large.
- For a code in no zone, or two zones without a row, the **Fallback travel
  time** is used.

To remove a zone or a row, clear its boxes and save.

### How the drive changes what customers can book

penciled plans for the worst case, so you are not promised in two places at
once. An example, with one-hour jobs:

- You have a job in the north, in the 8:00 to 10:00 window. You might arrive as
  late as 10:00 and be done at 11:00.
- A customer in the south looks at the 10:00 to 12:00 window. With a
  **45-minute** drive you can be there at 11:45, so the window is offered.
- With a **90-minute** drive it would be 12:30. That is too late, so they do
  not see that window.

It works the same way for a job you already have later in the day. Jobs in the
same window add no travel to each other. **Appointments per window** decides how
many fit, so keep that number low if the drives inside a window are long.

## On the day

Open **Today** for the list: each visit in order with its window, phone number,
address and notes, and the travel time between them. Beside the minutes you see
where they came from, **Travel table** or **Fallback travel time**.

- Tap a phone number to call, or an address to open it in your maps app.
- Press **On the way** to tell the customer you have set off, and **Mark done**
  when you finish: see [On the way, and done](guide/your-day.md#on-the-way-and-done).
- Press **Print** for a paper list with a box to tick for each job.

The customer's phone number and address are also in the emails and on your
calendar, so you can open the address from there.

If more than one truck goes out, add [crews](guide/crews.md).

## The same with files and commands

Each of these settings is also a line in a file: the service in
`types/<slug>.toml`, the area, zones and travel in `config.toml`. See
[`[service_area]`](config.md#service_area-optional) and
[Travel time](config.md#travel-time) in the settings reference.

On the command line you can see what a customer in one postal code is offered,
and print a day's list:

```bash
penciled check                                  # names any setting that is wrong
penciled slots estimate-visit --postal 32110    # the open windows for that code
penciled day 2027-03-12                         # that day's visits; leave the date out for today
```

Without `--postal`, `slots` uses the fallback travel time and says so.
