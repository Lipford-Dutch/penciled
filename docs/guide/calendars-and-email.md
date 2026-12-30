# Calendars, email and delivery

Open **Calendars & email**. It says whether each is set up, and links to
**Calendars**, **Email** and **Delivery**.

## Calendars

penciled reads your calendars so nobody can book a time when you are busy, and
can write each appointment to one of them.

| Your calendar | How to connect it |
|---|---|
| Google Calendar | [Google Calendar](../google-calendar.md) |
| Apple iCloud, Fastmail, Nextcloud | [Apple iCloud and CalDAV](../caldav.md) |
| HEY, Outlook and others with a feed address | [Add a calendar feed](../install.md#8-add-a-calendar-feed-ics): read only |

**Sync now** reads them all at once. Otherwise penciled reads them every 15
minutes. Beside each calendar you see **Synced**, or **Needs attention** with
the reason.

Removing a calendar asks first. Appointments already written to it stay there.

## Email

penciled sends through your own mailbox. Open **Email**, fill in your
provider's outgoing (SMTP) settings and press **Save mail settings**. Then use
**Send test message** to check. The steps are in
[Mail through your own mailbox](../install.md#9-mail-through-your-own-mailbox).

**Turn mail off** stops all email. Customers can still book, and the booking
page tells them to save the page instead.

## Delivery

**Delivery** lists what could not be sent: emails, reminders, calendar changes
and webhooks, each with the appointment and what went wrong. When all is well
it says **No failed or held deliveries.**

Fix the cause, such as a changed mailbox password, then press **Retry** beside
one, or **Retry all failed**. **Retry** sends only what has not gone out: if the
customer got their email and your copy failed, only your copy is sent. If penciled stopped in the middle of a send, it
tries again by itself, usually within a minute of starting.

## If sending is paused

After you restore a backup to another address, every admin page says **Outbound
delivery is paused**. penciled holds its emails, calendar changes and webhooks,
because a test copy could otherwise write to real customers.

1. Make sure this is the copy your customers really use.
2. Press **Resume sending**. The next page lists what will go out, and the
   public address penciled will remember.
3. Press **Resume sending** again, or **Keep paused**.

Do not resume a test copy. More about this is in
[Backup and restore](../backup.md).
