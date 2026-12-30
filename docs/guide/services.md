# Services

A service is one thing customers can book, such as an intro call or an
estimate visit. Each has its own link to send to people.

## Add or change a service

1. Open **Services** and press **New service**, or **Edit** beside one you
   have.
2. Give it a **Name** and choose a **Scheduling style**:
    - **Exact start times**: the customer picks 10:00 or 10:30.
    - **Arrival windows**: you promise to arrive between, say, 8:00 and 10:00.
3. Set the **Appointment length**, and tick how you meet (see
   [below](#how-you-meet)).
4. Fill in **Weekly hours**, such as `08:00-12:00, 13:00-17:00` or `8am-5pm`.
   Leave a day blank to keep it closed.
5. For arrival windows, fill in a **Start**, an **End** and the **Appointments
   per window** for each. Each window must fit inside that day's hours: see
   [below](#if-an-arrival-window-is-missing).
6. Press **Save service**.

The other boxes are optional:

| Box | What it does |
|---|---|
| **Spacing between start times** | How far apart the offered times are. Blank uses the length. |
| **Prep time before**, **Buffer after** | Time kept free around each appointment. |
| **Minimum notice** | The soonest someone can book, such as 24 hours from now. |
| **How far ahead (days)** | The furthest ahead someone can book. |
| **Online changes close** | How long before the start a customer can no longer cancel or move it from their link. After that, their page says to contact you and shows your business phone and email. You can still change it. |
| **Daily cap** | The most appointments in one day. 0 is no limit. |
| **Fallback travel time** | For visits: time kept between two visits when your travel table has no answer. |

### If an arrival window is missing

A window that does not fit inside the day's **Weekly hours** is not offered that
day. The service still saves, and you get no warning. With hours of
`08:00-14:00`, a window from 13:00 to 15:00 never shows.

It must also fit inside one stretch of hours. With `08:00-11:00, 11:00-15:00`, a
window from 10:00 to 12:00 is not offered. Write `08:00-15:00` instead.

After you change hours or windows, open your booking page and look at each day
of the week.

## How you meet

Tick every way the appointment can happen. With one ticked, the customer is
not asked. With several, the booking form asks **How would you like to meet?**

| Tick | The customer gets |
|---|---|
| **At your address** | A visit from you. They give their address first. It cannot be combined with other ways, so make a separate service for visits. |
| **At our office** | Your office address. Leave the box empty to use the one in **Settings → Business**. |
| **We call you** | A call from you. They give their phone number when booking. |
| **You call us** | The number to call. Leave it empty to use your business phone. |
| **Video call** | Your fixed link: a Zoom personal room, Teams, Meet, Whereby or any other. |
| **Google Meet** | A fresh link for each appointment, made by Google after they book. The box is grey until Google Calendar is connected and set to receive your bookings: see [Google Meet links](../google-calendar.md#google-meet-links-per-appointment). |
| **Other** | What you write there. |

Links, phone numbers and your office address are shown only after booking: on
the confirmation page, in emails and in the calendar event.

An appointment keeps what it was booked with, even if you change the service.
To change one, see
[Change how you meet](appointments.md#change-how-you-meet).

## Reminder emails

Under **Reminder emails**, type up to three times before the appointment, with
commas between them, such as `24h, 2h`. The shortest is `15m` and the longest
`168h` (a week). Leave it blank for none.

Reminders go to the customer, and only while [email](calendars-and-email.md#email)
is on. Cancelling an appointment stops them; moving it moves them. A change
here applies to appointments booked or moved from now on.

## Questions on the booking form

Under **Questions on the booking form** you can ask up to five questions.

1. Type the **Question** and choose an **Answer type**: **Short text**,
   **Choice from a list** or **Checkbox (yes or no)**.
2. For a choice, put 2 to 10 options, one per line.
3. Tick **Required** if it must be answered. A required checkbox must be
   ticked.
4. Press **Save service**.

The answers show on the appointment and on your schedule. To remove a
question, clear its text and save. If you only reword one, earlier answers stay
with it.

## Pause, archive or delete

- **Pause** stops new bookings for a while. **Resume** starts them again.
- **Archive** takes the service off your list and your booking page. Its link
  then says the service is no longer available. Appointments you already have
  are kept. **Show archived** brings it back into view, with **Restore**.
- **Delete** works only for a service that never had an appointment, and asks
  first.

The same settings as text files are in the
[settings reference](../config.md).
