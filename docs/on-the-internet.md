# Put it on the internet

A new penciled can only be opened on the computer it runs on. To let customers
in, give it a public `https` address of your own, such as
`https://book.example.com`. You need a domain name.

## 1. Choose a way

Two free ways:

- **A reverse proxy** on a server with a public IP address and a domain
  name pointing at it. [Caddy](https://caddyserver.com) gets the certificate
  for you. Its whole configuration (`Caddyfile`) is:

  ```
  book.example.com {
  	reverse_proxy 127.0.0.1:3003
  }
  ```

- **A Cloudflare Tunnel**, for a computer at home or the office with no
  public IP address. Cloudflare's free plan carries the traffic from your
  domain to penciled without opening a port on your router. Install
  `cloudflared`, create a tunnel and point a public hostname at
  `http://localhost:3003`, following Cloudflare's guide at
  <https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/>.

The examples use port 3003. If you changed the port, use yours.

## 2. Tell penciled the address

The links in emails, the Google sign-in and the code for your website all use
this address.

1. In the admin, open **Settings → Business**.
2. In **Public booking address**, type the whole address, starting with
   `https://`, with nothing after the name, not even a slash.
3. Press **Save business settings**. You see **Business settings saved.**

You can set it outside the admin instead: `PENCILED_BASE_URL` (Docker, systemd),
or `base_url` in [config.toml](config.md). If `PENCILED_BASE_URL` is set, it wins
over the box in the admin.

## 3. Check it

1. On your phone, turn Wi-Fi off and open the address. You see your booking page.
2. In the admin, look at **Public booking link** on the dashboard. It shows the
   new address.

## If you have not finished setup yet

A stranger may find the setup page before you use it. They cannot get past it
without the setup code, which penciled prints only in its own log. You can also
choose the code yourself, or set the password first: see
[The setup code](guide/first-run.md#the-setup-code).
