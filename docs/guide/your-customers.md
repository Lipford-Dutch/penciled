# What your customers see

Customers need no account and no app. They open your booking link, pick a time
and get an email.

To see it as they do, open your **Public booking link** from the dashboard and
book something with your own email address. Cancel it afterwards.

![Booking page on a phone: the service, a postal code check and a calendar of open days](../images/booking-phone.png){ width="260" }
![The page after booking, on a phone: You are booked, the time and address, and the buttons Add to calendar, Reschedule and Cancel booking](../images/booked-phone.png){ width="260" }

## Booking a time

1. Your link opens a list of your services. The link to one service, such as
   `https://book.example.com/intro-call`, goes straight to it.
2. For a visit, they type their postal code and press **Check**. If you do not
   go there, they see the message you wrote for that, and no times.
3. They pick a day, then a time or an arrival window. Days without a free time
   cannot be picked.
4. They fill in their name and email. A visit also needs a phone number and
   address. If the service can happen in several ways, they choose one under
   **How would you like to meet?** Your own questions come next.
5. They press **Confirm booking** and see **You are booked**.

For meetings, times are shown in the customer's own time zone, and they can
change it. For visits, times are in yours, because you go to them.

## After booking

The page that says **You are booked** is theirs to keep. It has the time, how
you meet, and these buttons:

| Button | What it does |
|---|---|
| **Add to calendar** | Saves the appointment as a calendar file. |
| **Reschedule** | Shows your open times. They pick one and press **Confirm new time**. |
| **Cancel booking** | Asks for a reason, if they want to give one, and then **Confirm cancellation**. The time is free again. |

If [email](calendars-and-email.md#email) is off, the page asks them to save it
instead, because it is the only way back to their booking.

You can stop online changes some time before the start, with **Online changes
close** on the [service](services.md#add-or-change-a-service). After that the
page asks them to contact you, and shows your business phone and email.

## The emails they get

| When | Subject starts with |
|---|---|
| They book, or you book for them | **Booking confirmed** |
| The time changes | **Booking rescheduled** |
| You change how you meet, or send corrected details | **Booking updated** |
| Google has made the meeting link | **Your meeting link** |
| Before the appointment, if you set [reminders](services.md#reminder-emails) | **Reminder** |
| Either of you cancels | **Booking cancelled** |
| You press [**On the way**](your-day.md#on-the-way-and-done) | **On the way** |
| You press **Mark done** | **Appointment complete** |

A confirmation has an invitation attached that adds the appointment to their
calendar, and links to move or cancel it. Replies go to your business email.

Your logo, color and footer text are under
[Settings → Brand & embed](settings.md#brand-and-website).

## If a customer says it does not work

| What they see | What it means | What to do |
|---|---|---|
| **No openings in** a month | Nothing is free that month. | Look at the service's **Weekly hours**, **Minimum notice** and **How far ahead**, and at your [days off](days-off.md). |
| **That slot was just taken** | Someone else booked it first. | They pick another time. |
| **Online booking is paused** | penciled does not know when you are busy, so it offers nothing. | Open **Calendars & email → Calendars** and fix the one that says **Needs attention**. |
| **No services are open for booking right now** | Every service is paused or archived. | **Resume** or **Restore** one under **Services**. |
| **Service no longer available** | That service is archived. | Send them the link to another, or press **Show archived** and **Restore** it. |
| **Page not found** | The service is paused or deleted, or the link has a mistake in it. | **Resume** the service, or send the link again. |
| **Too many booking requests from your address**, or **You already have the maximum number of upcoming bookings** | They reached one of your limits. | Book it for them, or change **Appointment limits** under **Settings → Business**. |
