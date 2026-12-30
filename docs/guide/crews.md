# Crews

Use crews when two or more people or trucks can be at different customers at
the same time. If there is only you, leave this empty.

With crews, a time stays open for booking as long as one crew is free. penciled
gives each appointment to a crew that is free, and picks the one with the
fewest appointments that day. Customers do not see which.

**Crews** is under **Settings**. It is hidden if you chose **I meet them** as
[how you meet customers](first-run.md#if-you-change-how-you-work).

## Add your crews

1. Open **Settings → Crews**.
2. Under **Add a crew**, type a **Crew name**, such as "Truck 1". Leave **Slug**
   blank: penciled makes this short name itself, for its files.
3. Press **Add crew**. You see **Crew added.**
4. Add the second one in the same way.

Appointments from before you had crews are **Unassigned**, and count for every
crew at that time. Open each one and [give it to a crew](#move-an-appointment-to-another-crew).

## Hours and calendars for one crew

Each crew has its own box on the page. Change it and press its save button,
such as **Save Truck 1**. You see **Crew updated.**

- **Custom weekly hours**: for a crew that works less than your service hours.
  A crew is booked only when both the service and the crew are open. Leave
  every day blank to use the service hours.
- **Calendars read for this crew**: tick the calendar that belongs to this
  crew. It then blocks only this crew. A calendar no crew has ticked blocks
  everyone.

A day off for one crew is set in the settings file: see
[`[[crews]]`](../config.md#crews-optional). A date under **Days off** closes
every crew.

## Which crews do which service

Every crew takes every service, calls included, until you say otherwise. Open
the service, tick the crews that can do it under **Eligible crews**, and save.

**Appointments per window** counts for each crew: with 2 per window and two
crews, four customers can book it. **Daily cap** counts all crews together.

## See one crew's day

**Today** groups the appointments by crew, with travel times for each. Press a
crew's name at the top to see and print only its appointments. **Week** and
**Appointments** have the same buttons.

## Move an appointment to another crew

1. Open the appointment and find **Reassign crew**.
2. Choose the crew and press **Reassign crew**.

You see **Crew updated.** Your calendar is changed; the customer is not
emailed. If that crew cannot take it, penciled says why, for example that it is
already busy.

When you book for a customer, you can choose the **Crew** yourself or leave it
at **Any available crew**.

## Pause or remove a crew

- **Pause**: untick **Active (takes new appointments)** and save. The
  appointments it already has stay.
- **Remove**: press **Remove**, then **Confirm removal**. penciled refuses
  while the crew has upcoming appointments, and lists them so you can move or
  cancel them first. Past appointments stay in your records.
