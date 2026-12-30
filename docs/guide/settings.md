# Settings

Open **Settings**. A second row of links leads to each page.

## Business

| Box | What it is for |
|---|---|
| **How you meet customers** | Shows or hides what is only for visits. See [If you change how you work](first-run.md#if-you-change-how-you-work). |
| **Business name** | What customers see. |
| **Default time zone**, **Clock format** | Your time zone, and 1:30 PM or 13:30. |
| **National holidays** | Closes United States federal holidays, or none. |
| **Business phone**, **Business email** | Shown on your booking pages and in customer emails. When a customer replies to an email, it goes to this address. |
| **Office address** | For services you hold at your office. Customers see it only after they book. |
| **Public booking address** | The address customers use, such as `https://book.example.com`. If `PENCILED_BASE_URL` is set, that wins. |
| **Appointment limits** | Stops one person, or a bot, from filling your calendar. 0 is no limit. |
| **Service area** | For visits: where you go. See [Say where you go](../service-business.md#2-say-where-you-go). |
| **Zones**, **Travel table** | For visits: how long the drive is. See [Say how long the drive is](../service-business.md#3-say-how-long-the-drive-is). |

Press **Save business settings**. You see **Business settings saved.**

## Brand and website

Under **Brand & embed**:

- **Accent color** is for the buttons on your booking pages and in emails, as
  a code such as `#0b6b7d`. When you save, penciled checks that it is easy to
  read and says so.
- **Upload a logo**: a PNG, JPEG or WebP file of at most 256 KB.
- **Custom footer text**: up to 500 characters at the bottom of customer emails.
- **Embed on your website**: which sites may show your booking page, and the
  code to paste. The steps are in [Booking on your website](website.md).

## Crews

If two or more people or trucks take appointments at the same time, add them
under **Crews**. Leave it empty if there is only you. See [Crews](crews.md).

## Integrations

**API tokens** let other programs and AI agents work with your appointments.
**Webhooks** tell another program when something is booked or changed. Both are
in the [API reference](../api.md).

## Password

Open **Settings → Password**, type your current password and a new one of at
least 12 characters, and press **Update password**. Every browser that was
signed in is signed out.

**If you forgot it**, set a new one on the computer penciled runs on, with
`penciled admin password`. With Docker:

```bash
printf '%s\n' 'your password' | docker compose exec -T penciled /penciled admin password
```

You stay signed in for 30 days, longer if you keep using it, up to 90. After
several wrong passwords, sign-in waits up to 15 minutes. More detail is in
[Signing in to the admin](../operations.md#signing-in-to-the-admin).

## Settings are files too

What you save in the admin goes into plain text files in your data folder:
`config.toml`, and one file per service under `types/`. Each page names its
file at the bottom, under **Advanced: where this is stored**. You can edit them
by hand; the [settings reference](../config.md) lists every one.

- penciled checks what you type before it saves, and names the box that is
  wrong.
- If a file changed while you had its page open, penciled does not write over
  it. It shows you both versions.
- Saving a page removes comments you typed into its file.
- Passwords and keys are kept in `secrets/`, readable only by penciled. The
  admin never shows them again: leave a password box blank to keep what is
  there.
