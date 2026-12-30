# Desktop app: local workspace and remote server mode

The Penciled desktop app (macOS, Windows, and Linux, built with Tauri v2) runs
offline-first by default with a bundled local Go `penciled` server and SQLite
database, and also supports connecting to any self-hosted remote Penciled
server (for example, `https://penciled.example.org`).

The window, the servers page and the care of the local server come from the
shell the Lipford-Dutch apps share,
[goc-desktop-kit](https://github.com/Lipford-Dutch/goc-desktop-kit). Penciled's
own part is in `desktop/src-tauri/src`: its name, logo and colours, and how its
server is started.

## Modes

### Local workspace (default)

On first launch, Penciled starts in **Local workspace** mode with zero setup:

- Launches the bundled `penciled` Go binary on a loopback port
  (`127.0.0.1`). The app keeps one port per data folder in
  `local-ports.json`, next to its own `server-profiles.json`, and reuses it
  on every launch while it is free; only when another program holds it does
  the app pick a new one and store that.
- Sets `PENCILED_BASE_URL` to that loopback address only while `config.toml`
  has no `[server] base_url`. Once you set your public address in
  **Settings**, emailed links use it. A new loopback port never pauses
  sending: penciled never records a loopback address, and once you set a
  real one that is what each launch compares (see
  [operations.md](operations.md#the-public-address-and-restore-protection)).
- Makes a new setup code each launch and passes it as
  `PENCILED_SETUP_CODE`, with `PENCILED_SETUP_PREFILL=1`. On first run the
  window opens `/admin/setup` with the code filled in, so you only choose a
  password. The code also stays out of `penciled.log`.
- Stores `config.toml`, `types/`, `penciled.db`, and `penciled.log` in the
  platform app data directory.
- Asks the local server to finish when you quit the app or switch to a remote
  server, and waits up to 10 seconds. On Windows the server is ended at once.
- If the local server stops by itself, says so and offers **Retry**, which goes
  back to the page you were on. A server left running by a crash is stopped at
  the next launch.
- Runs once: opening the app again shows the window that is already open.

### Remote server profiles

You can add one or more **Remote server** profiles to connect the desktop app
to a self-hosted Penciled instance:

1. Open the switcher from the menu bar: **Workspace → Switch Server / Workspace…**
   (or press `Cmd+Shift+S` on macOS / `Ctrl+Shift+S` on Windows and Linux).
2. Click **Add a server**.
3. Enter the server's origin URL (for example, `https://penciled.example.org`)
   and an optional friendly name (for example, `Shop bookings`).
4. Click **Save and connect**.

When a remote profile is active:

- Penciled stops the bundled local `penciled` server if it is running so no
  unnecessary background process is left behind.
- Your active profile and saved remote profiles persist across restarts in
  `server-profiles.json` inside the platform Tauri app config directory
  (written with `0600` permissions on Unix).
- If a remote server is offline or unreachable when connecting, Penciled shows
  a recovery screen with **Retry**, **Switch server…**, and
  **Use local workspace** instead of a dead browser error page.

You can switch back to **Local workspace** at any time from the switcher;
Penciled starts the local server again and navigates straight to your local
workspace.

## Security model

- **Origin-only URL validation:** Remote profiles must be `https://` origins
  without embedded credentials, paths, query strings, or fragments (for example,
  `https://penciled.example.org` or `https://penciled.example.org:8443`). Plain
  `http://` is permitted only for `http://localhost`, `http://127.0.0.1` and
  `http://[::1]` during local development. Non-HTTP schemes (`javascript:`, `file:`, `data:`,
  `ftp:`) are rejected. A saved server whose address is no longer accepted stays
  in the list, marked to edit or remove, and is not opened.
- **Strict webview navigation:** The main webview only navigates within the
  active profile's exact origin (plus Penciled's built-in launcher/switcher UI).
  Any link or redirect to another site opens in your default browser instead,
  while the app's window is in front, at most once in 2 seconds and 5 times a
  minute, so a page cannot open them by itself in a stream. Non-HTTP schemes and
  URLs containing credentials are blocked. Downloads come only from the active
  server.
- **No password storage:** The desktop app never stores raw passwords or API
  tokens. Sign in normally on each remote server's `/admin` login page; the
  webview keeps standard per-origin session cookies.
- **Scoped desktop IPC:** the shell's commands (adding, choosing and removing
  servers) are available only to the bundled local switcher
  UI via `desktop/src-tauri/capabilities/default.json` (`"local": true`, no
  `"remote"` entries) and are never exposed to remote web pages.
