# When something is wrong

Find what you see below. If nothing matches, start with the first section:
it usually names the problem.

## Ask penciled what is wrong

Run this on the computer penciled runs on. Use the line for the way you
installed it.

| Installed as | Check everything | Read what it has printed |
|---|---|---|
| The program | `./penciled check`, in the folder you start it from | The window it runs in |
| Docker | `docker compose exec penciled /penciled check` | `docker compose logs` |
| systemd | `runuser -u penciled -- env PENCILED_DATA=/var/lib/penciled penciled check`, as root | `journalctl -u penciled`, as root |

`check` looks for mistakes in your settings files, says how the last reading of
each calendar went, and tries to sign in to your mail server. It does not send
mail. If it finds a mistake in a settings file, it stops there: correct it and
run `check` again.

With Docker, `check` needs penciled to be running. If Docker says the container
`is restarting` or is not running, read the logs instead.

## penciled does not start

| It prints | What to do |
|---|---|
| `bind: address already in use` | Something else is using that port, often another copy of penciled. Stop the other one, or change the port: `addr` in [config.toml](../config.md), or `PENCILED_PORT` with [Docker](../install.md). |
| A file name, a setting and a reason, such as `config.toml: server.base_url: must be an absolute http or https URL` | Open that file, correct that setting, and start penciled again. [Settings files](../config.md) lists what each one accepts. |
| `environment:`, a name starting with `PENCILED_`, and a reason | Correct that value where you set it. With Docker that is the `.env` file; then run `docker compose up -d`. |

## Setup appears again, or everything is gone

penciled is probably reading a different folder from before. When it finds no
settings in a folder, it starts a new, empty one there, and prints
`no config.toml in` with the folder's name.

1. Do not fill in setup. Stop penciled.
2. Find your real data folder. It holds `config.toml`, `penciled.db` and a
   `types` folder.
3. Start penciled with that folder:
    - the program uses the folder named `data` inside the folder you start it
      from, unless you use `--data` or `PENCILED_DATA`;
    - with Docker, the data is in a Docker volume, not in a folder you can see.
      Run `docker compose up -d` in the same folder as before;
    - with systemd, it is `/var/lib/penciled`.

If the folder itself is lost, [restore your backup](../install.md#10-backup-and-restore).

## You cannot sign in

| You see | What to do |
|---|---|
| **That password is not right. Try again.** | Check Caps Lock and try again. If you forgot it, [set a new one](settings.md#password). |
| **Too many sign-in attempts** | Wait the number of seconds it says, up to 15 minutes, then try again. |
| It asks for a setup code | Setup is not finished. [Find the code](first-run.md#the-setup-code). If you did finish it before, see [Setup appears again](#setup-appears-again-or-everything-is-gone). |

## Customers cannot book

Open your booking page yourself, and compare what you see with
[If a customer says it does not work](your-customers.md#if-a-customer-says-it-does-not-work).

If the page opens but has fewer times than you expect, look at these in order:

1. The service, under **Services**: **Weekly hours**, **Minimum notice**,
   **How far ahead (days)** and **Daily cap**.
2. Your [days off](days-off.md).
3. Your own calendars. An event marked busy takes its time away.

If every page says **Something went wrong**, a settings file probably has a
mistake in it. Run `check`, as above.

If the page is missing from your own website, see
[If it does not show](website.md#if-it-does-not-show).

## A calendar needs attention

Open **Calendars & email → Calendars**. The calendar says what went wrong.

- Google: [When something goes wrong](../google-calendar.md#when-something-goes-wrong).
- iCloud and other CalDAV calendars:
  [When something fails](../caldav.md#when-something-fails).

A calendar that was read before keeps the busy times it last read. If one has
never been read, customers see **Online booking is paused** until it is fixed.

## Emails do not arrive

1. Open **Calendars & email → Delivery**. If a message is listed, it says what
   went wrong. Fix that, then press **Retry**.
2. If every page says **Outbound delivery is paused**, read
   [If sending is paused](calendars-and-email.md#if-sending-is-paused) before
   you press anything.
3. If nothing is listed, open **Calendars & email → Email** and use
   **Send test message**. If it does not come, look in your spam folder and check that the
   address is right.

If `check` says `mail: not configured`, penciled has no mail server yet. [Add one](calendars-and-email.md#email).

**The links in emails go to the wrong place.** They use your public address.
Correct
**Public booking address** under [Settings → Business](settings.md#business).

## A page will not save

| You see | What to do |
|---|---|
| **Form token expired** | Go back, reload the page and enter your change again. |
| **These settings changed since you opened this page** | They were changed somewhere else, such as another tab. Check what the page shows now, then make your change again. |

## If you are still stuck

[Open an issue on GitHub](https://github.com/Lipford-Dutch/penciled/issues).
Say which version you have (`penciled version` prints it), how you installed
it, what you did and what you saw. Issues are public, so leave out passwords,
keys, and customers' names and addresses.
