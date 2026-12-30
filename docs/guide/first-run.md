# First-run setup

The first time you open the admin, it asks a few questions, makes your first
service and signs you in. You need penciled running: see
[Install](../install.md).

## Answer the questions

1. Open `/admin`. On a new install you see **Set up your booking page**.
2. **How do you meet customers?** Choose **I meet them** (video, phone or your
   office), **I go to them**, or **Both**. You can change it later.
3. **Your video meeting link** (optional): paste a Zoom personal room, Teams,
   Meet or Whereby link if you meet by video.
4. **Setup code**: see [below](#the-setup-code). The desktop app fills it in.
5. **Password**: at least 12 characters, typed twice. This is how you sign in
   from now on.
6. **Business name** and **Time zone**. **Close on US national holidays** is
   ticked; untick it if you work on them.
7. Press **Finish setup**.

You land on the dashboard with a checklist, **Before you share your booking
link**. Work through it; it goes away when the rest is done.

The setup page is now closed for good. From here on, `/admin` asks for your
password.

## Your first service

penciled makes one service from your first answer:

| You chose | You get |
|---|---|
| **I meet them** or **Both** | **Intro call**: 30 minutes, Monday to Friday, 09:00 to 17:00. By video on your link if you gave one, otherwise you call the customer. |
| **I go to them** | **Estimate visit**: at the customer's address, with four arrival windows between 08:00 and 17:00. |

Change it, or add more, under [Services](services.md).

## The setup code

The code proves that you are the one who installed penciled, so a stranger who
finds a new install first cannot take it over. penciled prints a new one each
time it starts, until setup is finished:

```
penciled: admin setup is open at /admin/setup; setup code: k3td-9xwq-4hmn-p7ra
```

Look for that line where penciled's log goes:

- the terminal you ran `penciled serve` in;
- with Docker, `docker compose logs`;
- with systemd, `journalctl -u penciled`.

If there are several, use the last one. After five wrong codes from one
address, setup waits 15 minutes.

**To choose the code yourself**, set `PENCILED_SETUP_CODE` before you start
penciled. It then asks for yours and does not print it. With Docker, put
`PENCILED_SETUP_CODE=...` in the `.env` file beside `compose.yaml`; with
systemd, use `systemctl edit penciled`.

**To skip the setup page**, set the password from the command line first, with
`penciled admin password`. It asks twice and does not show what you type. With
Docker, pipe it in, since typing cannot be hidden there:

```bash
printf '%s\n' 'your password' | docker compose exec -T penciled /penciled admin password
```

## If you change how you work

Open **Settings → Business** and change **How you meet customers**, then
**Save business settings**.

With **I meet them**, the admin hides what is only for visits: the service
area, travel, crews, the **At your address** choice, and the **On the way** and
**Done** buttons. Nothing you already set up is removed, and it all comes back
if you switch. Your booking pages do not change.
