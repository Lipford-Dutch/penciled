#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod local_server;
mod profiles;

use profiles::{
    evaluate_navigation, is_bundled_ui_url, plan_switch, NavigationDecision, ProfileStore,
    RemoteProfileRecord, ServerMode, ServerProfile, SwitchPlan,
};
use serde::Serialize;
use std::cell::Cell;
use std::fs::{self, OpenOptions};
use std::io::{BufRead, BufReader, Read, Write};
use std::net::{SocketAddr, TcpListener, TcpStream, ToSocketAddrs};
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::{Arc, Mutex, MutexGuard, TryLockError};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};
use tauri::menu::{Menu, MenuBuilder, MenuItemBuilder, SubmenuBuilder};
use tauri::{AppHandle, Manager, State, WebviewWindowBuilder};
use url::Url;

#[cfg(target_os = "windows")]
use std::os::windows::process::CommandExt;

#[cfg(target_os = "windows")]
const CREATE_NO_WINDOW: u32 = 0x0800_0000;

const BIN_NAME: &str = if cfg!(target_os = "windows") {
    "penciled.exe"
} else {
    "penciled"
};

const MENU_OPEN_ADMIN: &str = "open_admin";
const MENU_OPEN_BOOKING_PAGE: &str = "open_booking_page";
const MENU_SWITCH_SERVER: &str = "switch_server";
const MENU_RELOAD_VIEW: &str = "reload_view";
/// Exit status of `penciled desktop-check`: its error output is for the owner.
const NOT_CLEAR: i32 = 75;
/// The line that it prints when an earlier server takes long to finish.
const STILL_FINISHING: &str = "finishing";
const SAY_FINISHING_AFTER: Duration = Duration::from_secs(3);
const SAY_FINISHING: &str =
    "Penciled is finishing an email from last time. This can take up to a minute.";
const SAY_STARTING: &str = "Starting local Penciled server…";
const LOCAL_START_TIMEOUT: Duration = Duration::from_secs(30);
/// How long a server may take to finish before it is ended. It needs up to 45
/// seconds, if it is sending an email and the mail server does not answer.
const LOCAL_STOP_TIMEOUT: Duration = Duration::from_secs(50);

type ChildSlot = Arc<Mutex<LocalServer>>;

/// The bundled server, and those that were told to stop and may still finish.
#[derive(Default)]
struct LocalServer {
    running: Option<Child>,
    stopping: Vec<JoinHandle<()>>,
}

struct RuntimeState {
    store: ProfileStore,
    /// Port of the bundled local server this app started, once it is listening.
    local_port: Option<u16>,
    /// The setup code of that server, needed until the owner sets a password.
    setup_code: Option<String>,
    /// The one origin the webview may show besides the bundled UI.
    allowed_origin: Option<String>,
    /// The origin the webview last reached successfully.
    active_origin: Option<String>,
    /// Bumped on every switch; background work from an older switch gives up.
    generation: u64,
    status_message: String,
    last_error: Option<String>,
    bundled_ui_base: String,
}

#[derive(Clone)]
struct AppState {
    runtime: Arc<Mutex<RuntimeState>>,
    child_slot: ChildSlot,
    /// Held while a server is started, so that two starts never overlap.
    starting: Arc<Mutex<()>>,
    config_path: PathBuf,
    app_data_dir: PathBuf,
}

#[derive(Debug, Clone, Serialize)]
struct DesktopStateSnapshot {
    profiles: Vec<ServerProfile>,
    /// Saved servers with an address that is no longer accepted.
    rejected_profiles: Vec<RemoteProfileRecord>,
    /// The owner has still to choose a server: open on the list.
    choice_pending: bool,
    active_profile_id: String,
    active_profile: ServerProfile,
    active_origin: Option<String>,
    local_running: bool,
    status_message: String,
    last_error: Option<String>,
}

impl AppState {
    fn snapshot(&self) -> DesktopStateSnapshot {
        let rt = self.runtime.lock().expect("runtime mutex poisoned");
        let active_profile = rt.store.active_profile();
        DesktopStateSnapshot {
            profiles: rt.store.all_profiles(),
            rejected_profiles: rt.store.rejected_profiles.clone(),
            choice_pending: rt.store.choice_pending,
            active_profile_id: active_profile.id.clone(),
            active_profile,
            active_origin: rt.active_origin.clone(),
            local_running: rt.local_port.is_some(),
            status_message: rt.status_message.clone(),
            last_error: rt.last_error.clone(),
        }
    }

    fn is_current_generation(&self, gen: u64) -> bool {
        self.runtime
            .lock()
            .map(|rt| rt.generation == gen)
            .unwrap_or(false)
    }

    /// Where the owner works on the connected server: the admin, which asks
    /// them to sign in when needed. A local workspace with no password yet
    /// opens setup with this launch's code filled in, because the app shows
    /// that code nowhere else. None while no server is connected.
    fn admin_url(&self) -> Option<Url> {
        let rt = self.runtime.lock().ok()?;
        let origin = rt.active_origin.as_deref()?;
        let needs_setup =
            rt.local_port.is_some() && !local_server::has_owner_password(&self.app_data_dir);
        let url = match rt.setup_code.as_deref() {
            Some(code) if needs_setup => format!("{origin}/admin/setup?code={code}"),
            _ => format!("{origin}/admin"),
        };
        Url::parse(&url).ok()
    }

    /// The page a Workspace menu item opens on the connected server.
    fn menu_url(&self, item: &str) -> Option<Url> {
        match item {
            MENU_OPEN_ADMIN => self.admin_url(),
            MENU_OPEN_BOOKING_PAGE => {
                let rt = self.runtime.lock().ok()?;
                Url::parse(rt.active_origin.as_deref()?).ok()
            }
            _ => None,
        }
    }

    fn bundled_ui_url(&self, query: Option<&str>) -> Url {
        let base = self
            .runtime
            .lock()
            .map(|rt| rt.bundled_ui_base.clone())
            .unwrap_or_else(|_| default_bundled_ui_base().to_string());
        let trimmed = base.trim_end_matches('/');
        let full = match query {
            Some(q) if !q.is_empty() => format!("{trimmed}/index.html?{q}"),
            _ => format!("{trimmed}/index.html"),
        };
        Url::parse(&full).expect("valid bundled UI URL")
    }
}

fn default_bundled_ui_base() -> &'static str {
    if cfg!(target_os = "windows") {
        "http://tauri.localhost"
    } else {
        "tauri://localhost"
    }
}

// ---------------------------------------------------------------------------
// Bundled penciled Go server
// ---------------------------------------------------------------------------

fn find_free_port() -> Result<u16, String> {
    let listener = TcpListener::bind("127.0.0.1:0")
        .map_err(|e| format!("failed to bind a local port: {e}"))?;
    let port = listener
        .local_addr()
        .map_err(|e| format!("failed to read bound port: {e}"))?
        .port();
    Ok(port)
}

// DMG, NSIS, deb and AppImage all preserve resources/bin below Tauri's resource dir.
fn penciled_binary_paths(resource_dir: Option<PathBuf>) -> Vec<PathBuf> {
    let roots = resource_dir.into_iter();
    #[cfg(debug_assertions)]
    let roots = roots.chain([PathBuf::from(env!("CARGO_MANIFEST_DIR"))]);

    roots
        .map(|root| root.join("resources").join("bin").join(BIN_NAME))
        .collect()
}

fn resolve_penciled_binary(app: &AppHandle) -> Result<PathBuf, String> {
    let resource_dir = app.path().resource_dir().map_err(|err| err.to_string());
    // Tauri rejects launcher paths containing symlinks on macOS.
    let mac_exe = if cfg!(target_os = "macos") && resource_dir.is_err() {
        std::env::current_exe().ok()
    } else {
        None
    };
    find_penciled_binary(resource_dir, mac_exe.as_deref())
}

fn find_penciled_binary(
    resource_dir: Result<PathBuf, String>,
    mac_exe: Option<&Path>,
) -> Result<PathBuf, String> {
    let root = match &resource_dir {
        Ok(dir) => Some(dir.clone()),
        Err(_) => mac_exe.and_then(|exe| {
            let real = exe.canonicalize().ok()?;
            let macos = real.parent()?;
            if !macos.ends_with("Contents/MacOS") {
                return None;
            }
            Some(macos.parent()?.join("Resources"))
        }),
    };
    let candidates = penciled_binary_paths(root);
    for path in &candidates {
        if path.is_file() {
            return Ok(path.clone());
        }
    }

    if let Err(err) = resource_dir {
        return Err(format!(
            "Could not locate the bundled {BIN_NAME} binary. Could not read the app's resource directory: {err}"
        ));
    }
    let searched = candidates
        .iter()
        .map(|p| p.display().to_string())
        .collect::<Vec<_>>()
        .join(", ");
    Err(format!(
        "The bundled {BIN_NAME} binary was not found (searched: {searched}). Reinstall the app."
    ))
}

/// Makes sure nothing else runs a server on the data folder, and stops one that
/// an earlier run of the app left. Err is the sentence for the owner: start
/// nothing then. What it did goes to penciled.log. `finishing` is called if that
/// server takes long to finish.
fn clear_data_folder(bin_path: &Path, data_dir: &Path, finishing: &dyn Fn()) -> Result<(), String> {
    let mut cmd = Command::new(bin_path);
    cmd.arg("desktop-check").arg("--data").arg(data_dir);
    cmd.stdin(Stdio::null())
        .stdout(server_log(data_dir))
        .stderr(Stdio::piped());
    #[cfg(target_os = "windows")]
    cmd.creation_flags(CREATE_NO_WINDOW);

    let failed = |how: String| {
        format!(
            "Penciled could not check that its data folder is free ({how}). Check penciled.log in your app data folder, then retry."
        )
    };
    let mut check = cmd.spawn().map_err(|e| failed(e.to_string()))?;
    let mut sentence = String::new();
    if let Some(stderr) = check.stderr.take() {
        for line in BufReader::new(stderr).lines().map_while(Result::ok) {
            if line == STILL_FINISHING {
                finishing();
            } else {
                sentence = line;
            }
        }
    }
    let status = check.wait().map_err(|e| failed(e.to_string()))?;
    if status.success() {
        return Ok(());
    }
    if status.code() == Some(NOT_CLEAR) && !sentence.is_empty() {
        return Err(sentence);
    }
    Err(failed(status.to_string()))
}

/// penciled.log, to add to; nothing when it cannot be opened.
fn server_log(data_dir: &Path) -> Stdio {
    OpenOptions::new()
        .create(true)
        .append(true)
        .open(data_dir.join("penciled.log"))
        .map_or_else(|_| Stdio::null(), Stdio::from)
}

/// Starts `penciled serve` for the data folder on 127.0.0.1:`port`. The
/// loopback address becomes the public address only when config.toml has no
/// base_url, so an owner's real address is never overridden. The setup code
/// lets the first-run page arrive filled in (see PENCILED_SETUP_PREFILL).
fn spawn_penciled(
    bin_path: &Path,
    data_dir: &Path,
    port: u16,
    setup_code: &str,
) -> Result<Child, String> {
    let addr = format!("127.0.0.1:{port}");

    let mut cmd = Command::new(bin_path);
    cmd.arg("serve")
        .arg("--data")
        .arg(data_dir)
        .arg("--addr")
        .arg(&addr)
        // The server stops when this closes, which the system does for us if the
        // app is force quit or crashes. The child slot keeps it open till then.
        .arg("--stop-with-app")
        .env("PENCILED_DATA", data_dir)
        .env("PENCILED_ADDR", &addr)
        .env("PENCILED_SETUP_CODE", setup_code)
        .env("PENCILED_SETUP_PREFILL", "1")
        .stdin(Stdio::piped())
        .stdout(server_log(data_dir))
        .stderr(server_log(data_dir));

    if local_server::config_has_base_url(data_dir) {
        cmd.env_remove("PENCILED_BASE_URL");
    } else {
        cmd.env("PENCILED_BASE_URL", format!("http://{addr}"));
    }

    #[cfg(target_os = "windows")]
    {
        cmd.creation_flags(CREATE_NO_WINDOW);
    }

    cmd.spawn()
        .map_err(|e| format!("failed to launch {}: {e}", bin_path.display()))
}

/// True when the local penciled server answers HTTP requests with 200 or 302.
fn check_http_ready(port: u16) -> bool {
    let addr: SocketAddr = ([127, 0, 0, 1], port).into();
    let Ok(mut stream) = TcpStream::connect_timeout(&addr, Duration::from_millis(250)) else {
        return false;
    };
    let _ = stream.set_read_timeout(Some(Duration::from_millis(500)));
    let _ = stream.set_write_timeout(Some(Duration::from_millis(500)));

    let request = format!("GET / HTTP/1.1\r\nHost: 127.0.0.1:{port}\r\nConnection: close\r\n\r\n");
    if stream.write_all(request.as_bytes()).is_err() {
        return false;
    }

    let mut buf = [0u8; 256];
    let Ok(n) = stream.read(&mut buf) else {
        return false;
    };
    if n == 0 {
        return false;
    }

    let header = String::from_utf8_lossy(&buf[..n]);
    let Some(status_line) = header.lines().next() else {
        return false;
    };
    let code = status_line
        .split_whitespace()
        .nth(1)
        .and_then(|s| s.parse::<u16>().ok());
    matches!(code, Some(200 | 302))
}

/// Tells a server to stop by closing its input, and waits for it. It is ended
/// only after `limit`: an email cut while it is sent would be sent again.
fn finish_server(mut child: Child, limit: Duration) {
    drop(child.stdin.take());
    let deadline = Instant::now() + limit;
    while matches!(child.try_wait(), Ok(None)) && Instant::now() < deadline {
        thread::sleep(Duration::from_millis(25));
    }
    let _ = child.kill();
    let _ = child.wait();
}

/// Tells the bundled local server to stop, if it is running. Does not wait.
fn stop_backend(child_slot: &ChildSlot) {
    if let Ok(mut slot) = child_slot.lock() {
        if let Some(child) = slot.running.take() {
            slot.stopping
                .push(thread::spawn(|| finish_server(child, LOCAL_STOP_TIMEOUT)));
        }
    }
}

/// Waits until no other start is under way. That takes long only when the other
/// one waits for a server to finish, so `finishing` is called then.
fn wait_for_turn<'a>(starting: &'a Mutex<()>, finishing: &dyn Fn()) -> MutexGuard<'a, ()> {
    let began = Instant::now();
    let mut told = false;
    loop {
        match starting.try_lock() {
            Ok(turn) => return turn,
            Err(TryLockError::Poisoned(e)) => return e.into_inner(),
            Err(TryLockError::WouldBlock) => {}
        }
        if !told && began.elapsed() > SAY_FINISHING_AFTER {
            told = true;
            finishing();
        }
        thread::sleep(Duration::from_millis(25));
    }
}

/// Waits for the servers that were told to stop. `finishing` is called if that
/// takes long.
fn wait_for_stopped(child_slot: &ChildSlot, finishing: &dyn Fn()) {
    let stopping = child_slot
        .lock()
        .map(|mut slot| std::mem::take(&mut slot.stopping))
        .unwrap_or_default();
    let began = Instant::now();
    let mut told = false;
    while stopping.iter().any(|server| !server.is_finished()) {
        if !told && began.elapsed() > SAY_FINISHING_AFTER {
            told = true;
            finishing();
        }
        thread::sleep(Duration::from_millis(25));
    }
}

// ---------------------------------------------------------------------------
// Remote servers
// ---------------------------------------------------------------------------

/// Checks that a remote origin answers before the webview goes there, so an
/// unreachable server shows penciled's recovery screen instead of a blank
/// browser error page.
fn probe_remote_origin(origin: &str) -> Result<(), String> {
    let parsed = Url::parse(origin).map_err(|e| format!("The server URL is not valid: {e}."))?;
    let host = parsed
        .host_str()
        .ok_or_else(|| "The server URL has no hostname.".to_string())?;
    let port = parsed
        .port_or_known_default()
        .ok_or_else(|| "The server URL has no port.".to_string())?;

    // url keeps IPv6 hosts bracketed; the resolver wants them bare.
    let lookup_host = host.trim_start_matches('[').trim_end_matches(']');
    let addrs: Vec<_> = (lookup_host, port)
        .to_socket_addrs()
        .map_err(|e| format!("Could not look up {host}: {e}."))?
        .collect();
    if addrs.is_empty() {
        return Err(format!("No network address was found for {host}."));
    }

    let mut last_err = None;
    let mut connected = None;
    for addr in addrs {
        match TcpStream::connect_timeout(&addr, Duration::from_secs(5)) {
            Ok(stream) => {
                connected = Some(stream);
                break;
            }
            Err(e) => last_err = Some(e),
        }
    }

    let Some(mut stream) = connected else {
        let detail = last_err
            .map(|e| e.to_string())
            .unwrap_or_else(|| "connection failed".to_string());
        return Err(format!("Could not reach {origin} ({detail})."));
    };

    // Plain http (localhost and 127.0.0.1 only): confirm an HTTP server answers.
    // For https the TLS handshake happens in the webview; a TCP connect is
    // enough to tell "offline" from "online".
    if parsed.scheme() == "http" {
        let _ = stream.set_read_timeout(Some(Duration::from_secs(3)));
        let _ = stream.set_write_timeout(Some(Duration::from_secs(3)));
        let host_header = match parsed.port() {
            Some(p) => format!("{host}:{p}"),
            None => host.to_string(),
        };
        let req =
            format!("GET /healthz HTTP/1.1\r\nHost: {host_header}\r\nConnection: close\r\n\r\n");
        if let Err(e) = stream.write_all(req.as_bytes()) {
            return Err(format!(
                "Connected to {origin}, but the request failed: {e}."
            ));
        }
        let mut buf = [0u8; 64];
        match stream.read(&mut buf) {
            Ok(n) if n > 0 => {
                if !String::from_utf8_lossy(&buf[..n]).starts_with("HTTP/") {
                    return Err(format!("{origin} did not answer as a web server."));
                }
            }
            Ok(_) => return Err(format!("{origin} closed the connection without answering.")),
            Err(e) => return Err(format!("{origin} did not answer in time: {e}.")),
        }
    }

    Ok(())
}

fn open_external_url(url: &Url) {
    let scheme = url.scheme();
    if (scheme != "http" && scheme != "https")
        || !url.username().is_empty()
        || url.password().is_some()
    {
        return;
    }

    // The URL is one argument to the opener, never part of a shell string.
    #[cfg(target_os = "macos")]
    {
        let _ = Command::new("open").arg(url.as_str()).spawn();
    }
    #[cfg(target_os = "linux")]
    {
        let _ = Command::new("xdg-open").arg(url.as_str()).spawn();
    }
    #[cfg(target_os = "windows")]
    {
        let mut cmd = Command::new("rundll32");
        cmd.args(["url.dll,FileProtocolHandler", url.as_str()])
            .creation_flags(CREATE_NO_WINDOW);
        let _ = cmd.spawn();
    }
}

// ---------------------------------------------------------------------------
// Webview helpers
// ---------------------------------------------------------------------------

fn js_string(s: &str) -> String {
    serde_json::to_string(s).unwrap_or_else(|_| "\"\"".to_string())
}

fn update_window_title(handle: &AppHandle, profile: &ServerProfile) {
    if let Some(win) = handle.get_webview_window("main") {
        let title = match profile.mode {
            ServerMode::Local => "Penciled".to_string(),
            ServerMode::Remote => format!("Penciled — {}", profile.name),
        };
        let _ = win.set_title(&title);
    }
}

fn navigate_webview(handle: &AppHandle, url: &Url) {
    if let Some(win) = handle.get_webview_window("main") {
        let _ = win.navigate(url.clone());
    }
}

/// Status and errors are drawn by the bundled UI. If the webview is showing a
/// server page, go back to the bundled UI; on load it reads the state and
/// shows the latest status or error itself.
fn show_in_bundled_ui(handle: &AppHandle, state: &AppState, js: &str) {
    let Some(win) = handle.get_webview_window("main") else {
        return;
    };
    let on_bundled_ui = win.url().map(|u| is_bundled_ui_url(&u)).unwrap_or(false);
    if on_bundled_ui {
        let _ = win.eval(js);
    } else {
        let _ = win.navigate(state.bundled_ui_url(None));
    }
}

fn show_ui_status(handle: &AppHandle, state: &AppState, msg: &str) {
    if let Ok(mut rt) = state.runtime.lock() {
        rt.status_message = msg.to_string();
        rt.last_error = None;
    }
    let js = format!(
        "window.__setStatus && window.__setStatus({});",
        js_string(msg)
    );
    show_in_bundled_ui(handle, state, &js);
}

fn show_ui_error(handle: &AppHandle, state: &AppState, msg: &str) {
    if let Ok(mut rt) = state.runtime.lock() {
        rt.last_error = Some(msg.to_string());
    }
    let js = format!(
        "window.__showError && window.__showError({});",
        js_string(msg)
    );
    show_in_bundled_ui(handle, state, &js);
}

fn show_error_if_current(handle: &AppHandle, state: &AppState, generation: u64, msg: &str) {
    if state.is_current_generation(generation) {
        show_ui_error(handle, state, msg);
    }
}

// ---------------------------------------------------------------------------
// Switching
// ---------------------------------------------------------------------------

fn activate_profile(handle: AppHandle, state: AppState, target: ServerProfile) {
    update_window_title(&handle, &target);

    // Probe the local server without holding the lock: the navigation guard
    // reads the same lock on every page load.
    let known_port = state.runtime.lock().ok().and_then(|rt| rt.local_port);
    let local_healthy = known_port.map(check_http_ready).unwrap_or(false);

    let (generation, plan) = {
        let mut rt = state.runtime.lock().expect("runtime mutex poisoned");
        rt.generation = rt.generation.wrapping_add(1);
        rt.last_error = None;
        if !local_healthy {
            rt.local_port = None;
        }
        (
            rt.generation,
            plan_switch(rt.local_port, &target, local_healthy),
        )
    };

    let plan = match plan {
        Ok(p) => p,
        Err(e) => {
            show_ui_error(&handle, &state, &e);
            return;
        }
    };

    match plan {
        SwitchPlan::ReuseLocal { port, origin } => {
            if let Ok(mut rt) = state.runtime.lock() {
                rt.local_port = Some(port);
                rt.allowed_origin = Some(origin.clone());
                rt.active_origin = Some(origin);
                rt.status_message = "Connected to the local workspace.".to_string();
            }
            if let Some(url) = state.admin_url() {
                navigate_webview(&handle, &url);
            }
        }
        SwitchPlan::ConnectRemote {
            origin,
            profile_name,
        } => {
            // Never leave the bundled server running behind a remote profile.
            // Stopping unconditionally also ends a server that is still
            // starting from an earlier switch.
            stop_backend(&state.child_slot);

            if let Ok(mut rt) = state.runtime.lock() {
                rt.local_port = None;
                rt.allowed_origin = Some(origin.clone());
                rt.active_origin = None;
            }
            show_ui_status(&handle, &state, &format!("Connecting to {origin}…"));

            thread::spawn(move || {
                let result = probe_remote_origin(&origin);
                if !state.is_current_generation(generation) {
                    return;
                }
                match result {
                    Ok(()) => {
                        if let Ok(mut rt) = state.runtime.lock() {
                            if rt.generation != generation {
                                return;
                            }
                            rt.allowed_origin = Some(origin.clone());
                            rt.active_origin = Some(origin);
                            rt.status_message = format!("Connected to {profile_name}.");
                            rt.last_error = None;
                        }
                        if let Some(url) = state.admin_url() {
                            navigate_webview(&handle, &url);
                        }
                    }
                    Err(e) => show_ui_error(
                        &handle,
                        &state,
                        &format!(
                            "Could not reach {profile_name}. {e} Check your connection and retry, or switch servers."
                        ),
                    ),
                }
            });
        }
        SwitchPlan::StartLocal => {
            stop_backend(&state.child_slot);
            if let Ok(mut rt) = state.runtime.lock() {
                rt.local_port = None;
                rt.allowed_origin = None;
                rt.active_origin = None;
            }
            show_ui_status(&handle, &state, SAY_STARTING);

            thread::spawn(move || start_local(handle, state, generation));
        }
    }
}

/// Starts the bundled penciled server and navigates to it once HTTP answers.
/// Every step checks the generation so a newer switch wins.
fn start_local(handle: AppHandle, state: AppState, generation: u64) {
    if let Err(e) = fs::create_dir_all(&state.app_data_dir) {
        show_error_if_current(
            &handle,
            &state,
            generation,
            &format!(
                "Could not prepare the data folder {}: {e}.",
                state.app_data_dir.display()
            ),
        );
        return;
    }

    let bin_path = match resolve_penciled_binary(&handle) {
        Ok(p) => p,
        Err(e) => return show_error_if_current(&handle, &state, generation, &e),
    };
    let told = Cell::new(false);
    let finishing = || {
        if state.is_current_generation(generation) {
            told.set(true);
            show_ui_status(&handle, &state, SAY_FINISHING);
        }
    };
    let starting = wait_for_turn(&state.starting, &finishing);
    wait_for_stopped(&state.child_slot, &finishing);
    if let Err(sentence) = clear_data_folder(&bin_path, &state.app_data_dir, &finishing) {
        return show_error_if_current(&handle, &state, generation, &sentence);
    }
    if told.get() && state.is_current_generation(generation) {
        show_ui_status(&handle, &state, SAY_STARTING);
    }
    // One port per data folder, kept next to the app's own settings, so the
    // local address stays the same from one launch to the next.
    let ports_path = state.config_path.with_file_name(local_server::PORTS_FILE);
    let port = match local_server::choose_port(
        &ports_path,
        &state.app_data_dir,
        local_server::port_is_free,
        find_free_port,
    ) {
        Ok(p) => p,
        Err(e) => return show_error_if_current(&handle, &state, generation, &e),
    };

    if !state.is_current_generation(generation) {
        return;
    }

    let setup_code = local_server::new_setup_code();
    let child = match spawn_penciled(&bin_path, &state.app_data_dir, port, &setup_code) {
        Ok(c) => c,
        Err(e) => return show_error_if_current(&handle, &state, generation, &e),
    };

    // Hand the child over while holding the runtime lock, so a switch that
    // bumps the generation afterwards always finds it in the slot to stop.
    let stale = {
        let rt = state.runtime.lock().expect("runtime mutex poisoned");
        if rt.generation != generation {
            Some(child)
        } else {
            let mut slot = state.child_slot.lock().expect("child mutex poisoned");
            slot.running.replace(child)
        }
    };
    let superseded = !state.is_current_generation(generation);
    if let Some(old) = stale {
        finish_server(old, LOCAL_STOP_TIMEOUT);
    }
    drop(starting);
    if superseded {
        return;
    }

    let local_origin = format!("http://127.0.0.1:{port}");
    let deadline = Instant::now() + LOCAL_START_TIMEOUT;
    while Instant::now() < deadline {
        if !state.is_current_generation(generation) {
            return;
        }

        if check_http_ready(port) {
            {
                let Ok(mut rt) = state.runtime.lock() else {
                    return;
                };
                if rt.generation != generation {
                    return;
                }
                rt.local_port = Some(port);
                rt.setup_code = Some(setup_code);
                rt.allowed_origin = Some(local_origin.clone());
                rt.active_origin = Some(local_origin);
                rt.status_message = "Connected to the local workspace.".to_string();
                rt.last_error = None;
            }
            if let Some(url) = state.admin_url() {
                navigate_webview(&handle, &url);
            }
            return;
        }

        // Give up early if the server exited.
        let exited = state.child_slot.lock().ok().and_then(|mut slot| {
            slot.running
                .as_mut()
                .and_then(|c| c.try_wait().ok().flatten())
        });
        if let Some(status) = exited {
            if state.is_current_generation(generation) {
                stop_backend(&state.child_slot);
                // Two apps opened at the same moment can both find the folder
                // free. The server that came second stops, and this says why.
                let message = clear_data_folder(&bin_path, &state.app_data_dir, &|| {})
                    .err()
                    .unwrap_or_else(|| {
                        format!(
                            "The penciled server stopped while starting ({status}). Check penciled.log in your app data folder, then retry."
                        )
                    });
                show_error_if_current(&handle, &state, generation, &message);
            }
            return;
        }

        thread::sleep(Duration::from_millis(150));
    }

    if state.is_current_generation(generation) {
        stop_backend(&state.child_slot);
        show_ui_error(
            &handle,
            &state,
            "The penciled server did not start within 30 seconds. Check penciled.log in your app data folder, then retry.",
        );
    }
}

// ---------------------------------------------------------------------------
// Menu
// ---------------------------------------------------------------------------

fn build_menu(handle: &AppHandle) -> tauri::Result<Menu<tauri::Wry>> {
    let admin_item = MenuItemBuilder::with_id(MENU_OPEN_ADMIN, "Open Admin").build(handle)?;
    let booking_page_item =
        MenuItemBuilder::with_id(MENU_OPEN_BOOKING_PAGE, "Open Booking Page").build(handle)?;
    let switch_item = MenuItemBuilder::with_id(MENU_SWITCH_SERVER, "Switch Server / Workspace…")
        .accelerator("CmdOrCtrl+Shift+S")
        .build(handle)?;
    let reload_item = MenuItemBuilder::with_id(MENU_RELOAD_VIEW, "Reload")
        .accelerator("CmdOrCtrl+R")
        .build(handle)?;

    let edit_menu = SubmenuBuilder::new(handle, "Edit")
        .undo()
        .redo()
        .separator()
        .cut()
        .copy()
        .paste()
        .select_all()
        .build()?;

    #[cfg(target_os = "macos")]
    {
        let app_menu = SubmenuBuilder::new(handle, "Penciled")
            .about(None)
            .separator()
            .services()
            .separator()
            .hide()
            .hide_others()
            .show_all()
            .separator()
            .quit()
            .build()?;

        let workspace_menu = SubmenuBuilder::new(handle, "Workspace")
            .item(&admin_item)
            .item(&booking_page_item)
            .separator()
            .item(&switch_item)
            .item(&reload_item)
            .separator()
            .close_window()
            .build()?;

        let window_menu = SubmenuBuilder::new(handle, "Window")
            .minimize()
            .maximize()
            .build()?;

        MenuBuilder::new(handle)
            .item(&app_menu)
            .item(&workspace_menu)
            .item(&edit_menu)
            .item(&window_menu)
            .build()
    }

    #[cfg(not(target_os = "macos"))]
    {
        let workspace_menu = SubmenuBuilder::new(handle, "Workspace")
            .item(&admin_item)
            .item(&booking_page_item)
            .separator()
            .item(&switch_item)
            .item(&reload_item)
            .separator()
            .item(&tauri::menu::PredefinedMenuItem::quit(handle, None)?)
            .build()?;

        MenuBuilder::new(handle)
            .item(&workspace_menu)
            .item(&edit_menu)
            .build()
    }
}

// ---------------------------------------------------------------------------
// Commands for the bundled UI (capabilities/default.json grants them to local
// assets only; remote pages never get IPC)
// ---------------------------------------------------------------------------

#[tauri::command]
fn get_desktop_state(state: State<'_, AppState>) -> DesktopStateSnapshot {
    state.snapshot()
}

#[tauri::command]
fn connect_profile(
    handle: AppHandle,
    state: State<'_, AppState>,
    id: String,
) -> Result<DesktopStateSnapshot, String> {
    let target = {
        let mut rt = state.runtime.lock().expect("runtime mutex poisoned");
        let profile = rt.store.select_profile(&id)?;
        rt.store.save(&state.config_path)?;
        profile
    };
    activate_profile(handle, state.inner().clone(), target);
    Ok(state.snapshot())
}

#[tauri::command]
fn retry_active(handle: AppHandle, state: State<'_, AppState>) -> DesktopStateSnapshot {
    let target = {
        let rt = state.runtime.lock().expect("runtime mutex poisoned");
        rt.store.active_profile()
    };
    activate_profile(handle, state.inner().clone(), target);
    state.snapshot()
}

#[tauri::command]
fn add_remote_profile(
    state: State<'_, AppState>,
    name: String,
    url: String,
) -> Result<DesktopStateSnapshot, String> {
    {
        let mut rt = state.runtime.lock().expect("runtime mutex poisoned");
        rt.store.add_remote(&name, &url)?;
        rt.store.save(&state.config_path)?;
    }
    Ok(state.snapshot())
}

#[tauri::command]
fn update_remote_profile(
    state: State<'_, AppState>,
    id: String,
    name: String,
    url: String,
) -> Result<DesktopStateSnapshot, String> {
    {
        let mut rt = state.runtime.lock().expect("runtime mutex poisoned");
        let updated = rt.store.update_remote(&id, &name, &url)?;
        if rt.store.active_profile_id == updated.id {
            // The old origin is no longer trusted; connecting again probes the new one.
            rt.allowed_origin = updated.url.clone();
            rt.active_origin = None;
        }
        rt.store.save(&state.config_path)?;
    }
    Ok(state.snapshot())
}

#[tauri::command]
fn remove_remote_profile(
    handle: AppHandle,
    state: State<'_, AppState>,
    id: String,
) -> Result<DesktopStateSnapshot, String> {
    let (was_active, fallback_profile) = {
        let mut rt = state.runtime.lock().expect("runtime mutex poisoned");
        let was_active = rt.store.remove_remote_and_save(&id, &state.config_path)?;
        if was_active {
            rt.allowed_origin = None;
            rt.active_origin = None;
        }
        (was_active, rt.store.active_profile())
    };
    if was_active {
        update_window_title(&handle, &fallback_profile);
    }
    Ok(state.snapshot())
}

#[tauri::command]
fn return_to_active(handle: AppHandle, state: State<'_, AppState>) -> Result<(), String> {
    let profile = {
        let rt = state.runtime.lock().expect("runtime mutex poisoned");
        rt.store.active_profile()
    };
    match state.admin_url() {
        Some(url) => {
            update_window_title(&handle, &profile);
            navigate_webview(&handle, &url);
        }
        None => activate_profile(handle, state.inner().clone(), profile),
    }
    Ok(())
}

fn main() {
    let app = tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![
            get_desktop_state,
            connect_profile,
            retry_active,
            add_remote_profile,
            update_remote_profile,
            remove_remote_profile,
            return_to_active,
        ])
        .setup(move |app| {
            let handle = app.handle().clone();

            let app_data_dir = handle
                .path()
                .app_data_dir()
                .unwrap_or_else(|_| std::env::temp_dir().join("com.lipforddutch.penciled"));
            let app_config_dir = handle
                .path()
                .app_config_dir()
                .unwrap_or_else(|_| app_data_dir.clone());
            fs::create_dir_all(&app_config_dir)?;

            let config_path = app_config_dir.join("server-profiles.json");
            let store = ProfileStore::load(&config_path);
            let startup_profile = store.startup_profile();

            let runtime = Arc::new(Mutex::new(RuntimeState {
                store,
                local_port: None,
                setup_code: None,
                allowed_origin: startup_profile.as_ref().and_then(|p| p.url.clone()),
                active_origin: None,
                generation: 0,
                status_message: SAY_STARTING.to_string(),
                last_error: None,
                bundled_ui_base: default_bundled_ui_base().to_string(),
            }));

            let state = AppState {
                runtime: Arc::clone(&runtime),
                child_slot: Arc::default(),
                starting: Arc::default(),
                config_path,
                app_data_dir,
            };

            app.set_menu(build_menu(&handle)?)?;

            // The window is created here, not from tauri.conf.json
            // ("create": false), so the navigation guard is in place before
            // the first page loads.
            let win_cfg = app
                .config()
                .app
                .windows
                .iter()
                .find(|w| w.label == "main")
                .cloned()
                .ok_or("missing main window configuration")?;

            let runtime_for_nav = Arc::clone(&runtime);
            let window = WebviewWindowBuilder::from_config(&handle, &win_cfg)?
                .on_navigation(move |url| {
                    let allowed = runtime_for_nav
                        .lock()
                        .ok()
                        .and_then(|rt| rt.allowed_origin.clone());
                    match evaluate_navigation(url, allowed.as_deref()) {
                        NavigationDecision::AllowInWebview => true,
                        NavigationDecision::OpenExternal => {
                            open_external_url(url);
                            false
                        }
                        NavigationDecision::Block => false,
                    }
                })
                .build()?;

            // Record the bundled UI origin Tauri uses on this platform.
            if let Ok(initial_url) = window.url() {
                if is_bundled_ui_url(&initial_url) {
                    if let Some(host) = initial_url.host_str() {
                        let scheme = initial_url.scheme();
                        let base = match initial_url.port() {
                            Some(p) => format!("{scheme}://{host}:{p}"),
                            None => format!("{scheme}://{host}"),
                        };
                        if let Ok(mut rt) = runtime.lock() {
                            rt.bundled_ui_base = base;
                        }
                    }
                }
            }

            app.manage(state.clone());

            let state_for_menu = state.clone();
            app.on_menu_event(move |app_handle, event| match event.id().as_ref() {
                MENU_SWITCH_SERVER => {
                    let switcher_url = state_for_menu.bundled_ui_url(Some("view=switcher"));
                    navigate_webview(app_handle, &switcher_url);
                }
                MENU_RELOAD_VIEW => {
                    if let Some(win) = app_handle.get_webview_window("main") {
                        let _ = win.eval("window.location.reload();");
                    }
                }
                item => {
                    if let Some(url) = state_for_menu.menu_url(item) {
                        navigate_webview(app_handle, &url);
                    }
                }
            });

            // When the active server's address is no longer accepted, wait for
            // the owner to choose instead of opening another one unasked.
            if let Some(profile) = startup_profile {
                activate_profile(handle, state, profile);
            }
            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("error while building Penciled desktop application");

    // Nothing stops the server here. Its input closes when the app ends, on a
    // quit as after a force quit, and then it finishes what it is doing. If it
    // hangs, the next start ends it.
    app.run(|_app_handle, _event| {});
}

#[cfg(test)]
mod tests {
    use super::*;

    /// An app connected to the local server, or to `remote` when given.
    fn connected_state(remote: Option<&str>) -> AppState {
        let dir = std::env::temp_dir().join(format!("penciled-landing-{}", rand::random::<u64>()));
        fs::create_dir_all(dir.join("secrets")).unwrap();
        let origin = remote.unwrap_or("http://127.0.0.1:41001").to_string();
        AppState {
            runtime: Arc::new(Mutex::new(RuntimeState {
                store: ProfileStore::load(&dir.join("server-profiles.json")),
                local_port: remote.is_none().then_some(41001),
                setup_code: Some("abcd-efgh".to_string()),
                allowed_origin: Some(origin.clone()),
                active_origin: Some(origin),
                generation: 0,
                status_message: String::new(),
                last_error: None,
                bundled_ui_base: default_bundled_ui_base().to_string(),
            })),
            child_slot: Arc::default(),
            starting: Arc::default(),
            config_path: dir.join("server-profiles.json"),
            app_data_dir: dir,
        }
    }

    #[cfg(unix)]
    #[test]
    fn a_server_told_to_stop_may_finish_and_a_hung_one_is_ended() {
        let start = |script: &str| {
            Command::new("/bin/sh")
                .args(["-c", script])
                .stdin(Stdio::piped())
                .spawn()
                .unwrap()
        };
        let done = std::env::temp_dir().join(format!("penciled-stop-{}", rand::random::<u64>()));
        let slot = ChildSlot::default();
        slot.lock().unwrap().running = Some(start(&format!(
            "cat; sleep 0.5; echo done > '{}'",
            done.display()
        )));
        let began = Instant::now();
        stop_backend(&slot);
        assert!(began.elapsed() < Duration::from_millis(400), "it waited");
        assert!(slot.lock().unwrap().running.is_none());
        wait_for_stopped(&slot, &|| panic!("too soon to say so"));
        assert!(done.exists(), "it was cut off");
        fs::remove_file(done).unwrap();

        let began = Instant::now();
        finish_server(start("exec sleep 30"), Duration::from_millis(200));
        assert!(began.elapsed() < Duration::from_secs(10));
    }

    #[test]
    fn a_second_start_says_that_it_waits_for_the_first() {
        let starting = Mutex::new(());
        let told = Cell::new(0);
        let say = || told.set(told.get() + 1);
        drop(wait_for_turn(&starting, &say));
        assert_eq!(told.get(), 0, "nobody was starting");
        thread::scope(|s| {
            let (held, wait) = std::sync::mpsc::channel();
            let starting = &starting;
            s.spawn(move || {
                let _first = starting.lock().unwrap();
                held.send(()).unwrap();
                thread::sleep(SAY_FINISHING_AFTER + Duration::from_millis(700));
            });
            wait.recv().unwrap();
            drop(wait_for_turn(starting, &say));
        });
        assert_eq!(told.get(), 1);
    }

    #[cfg(unix)]
    #[test]
    fn the_check_says_when_a_server_is_finishing_and_why_none_may_start() {
        use std::os::unix::fs::PermissionsExt;
        let dir = std::env::temp_dir().join(format!("penciled-check-{}", rand::random::<u64>()));
        fs::create_dir_all(&dir).unwrap();
        let run = |script: &str| {
            let bin = dir.join(format!("check-{}", rand::random::<u64>()));
            fs::write(&bin, format!("#!/bin/sh\n{script}\n")).unwrap();
            fs::set_permissions(&bin, fs::Permissions::from_mode(0o700)).unwrap();
            let told = Cell::new(0);
            let result = clear_data_folder(&bin, &dir, &|| told.set(told.get() + 1));
            (told.get(), result)
        };
        assert_eq!(run("exit 0"), (0, Ok(())));
        assert_eq!(run("echo finishing >&2"), (1, Ok(())));
        assert_eq!(
            run("echo finishing >&2; echo It is open. >&2; exit 75"),
            (1, Err("It is open.".to_string()))
        );
        assert!(run("exit 3").1.unwrap_err().contains("could not check"));
        fs::remove_dir_all(dir).unwrap();
    }

    fn set_owner_password(state: &AppState) {
        fs::write(state.app_data_dir.join("secrets/admin-password"), b"x").unwrap();
    }

    fn address(url: Option<Url>) -> String {
        url.map(String::from).unwrap_or_default()
    }

    #[test]
    fn local_workspace_opens_setup_first_and_the_admin_on_later_starts() {
        let state = connected_state(None);
        let first = address(state.admin_url());
        set_owner_password(&state);
        let second = address(state.admin_url());
        fs::remove_dir_all(&state.app_data_dir).unwrap();
        assert_eq!(first, "http://127.0.0.1:41001/admin/setup?code=abcd-efgh");
        assert_eq!(second, "http://127.0.0.1:41001/admin");
    }

    #[test]
    fn remote_server_opens_the_admin_and_never_gets_the_setup_code() {
        let state = connected_state(Some("https://book.example.com"));
        let url = address(state.admin_url());
        fs::remove_dir_all(&state.app_data_dir).unwrap();
        assert_eq!(url, "https://book.example.com/admin");
    }

    #[test]
    fn menu_opens_the_admin_and_the_booking_page() {
        let state = connected_state(None);
        let before_setup = address(state.menu_url(MENU_OPEN_ADMIN));
        set_owner_password(&state);
        let admin = address(state.menu_url(MENU_OPEN_ADMIN));
        let booking = address(state.menu_url(MENU_OPEN_BOOKING_PAGE));
        state.runtime.lock().unwrap().active_origin = None;
        let not_connected = [MENU_OPEN_ADMIN, MENU_OPEN_BOOKING_PAGE].map(|i| state.menu_url(i));
        fs::remove_dir_all(&state.app_data_dir).unwrap();
        assert_eq!(
            before_setup,
            "http://127.0.0.1:41001/admin/setup?code=abcd-efgh"
        );
        assert_eq!(admin, "http://127.0.0.1:41001/admin");
        assert_eq!(booking, "http://127.0.0.1:41001/");
        assert_eq!(not_connected, [None, None]);
    }

    #[cfg(unix)]
    #[test]
    fn finds_server_through_symlinked_mac_bundle() {
        let dir = std::env::temp_dir().join(format!("penciled-bundle-{}", rand::random::<u64>()));
        let bundle = dir.join("Penciled.app");
        let link = dir.join("linked.app");
        let launcher = "Contents/MacOS/penciled-desktop";
        let server = bundle.join("Contents/Resources/resources/bin/penciled");
        fs::create_dir_all(bundle.join("Contents/MacOS")).unwrap();
        fs::create_dir_all(server.parent().unwrap()).unwrap();
        fs::write(bundle.join(launcher), b"").unwrap();
        fs::write(&server, b"").unwrap();
        std::os::unix::fs::symlink(&bundle, &link).unwrap();

        let result =
            find_penciled_binary(Err("symlink in path".into()), Some(&link.join(launcher)));
        let expected = server.canonicalize().unwrap();
        fs::remove_dir_all(dir).unwrap();
        assert_eq!(result, Ok(expected));
    }

    #[test]
    fn server_search_only_uses_packaged_and_development_paths() {
        let server = if cfg!(windows) {
            "resources/bin/penciled.exe"
        } else {
            "resources/bin/penciled"
        };
        let root = PathBuf::from("bundle");
        let mut expected = vec![root.join(server)];
        if cfg!(debug_assertions) {
            expected.push(Path::new(env!("CARGO_MANIFEST_DIR")).join(server));
        }
        assert_eq!(penciled_binary_paths(Some(root)), expected);
        assert_eq!(penciled_binary_paths(None), expected[1..]);
    }

    #[test]
    fn probe_remote_origin_detects_reachable_and_unreachable_http_servers() {
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let port = listener.local_addr().unwrap().port();
        let server = thread::spawn(move || {
            if let Ok((mut stream, _)) = listener.accept() {
                let mut req = [0u8; 256];
                let _ = stream.read(&mut req);
                let _ = stream.write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok");
            }
        });

        assert!(probe_remote_origin(&format!("http://127.0.0.1:{port}")).is_ok());
        let _ = server.join();

        let closed_port = find_free_port().unwrap();
        assert!(probe_remote_origin(&format!("http://127.0.0.1:{closed_port}")).is_err());
    }

    #[test]
    fn probe_rejects_a_non_http_answer() {
        let listener = TcpListener::bind("127.0.0.1:0").unwrap();
        let port = listener.local_addr().unwrap().port();
        let server = thread::spawn(move || {
            if let Ok((mut stream, _)) = listener.accept() {
                let mut req = [0u8; 256];
                let _ = stream.read(&mut req);
                let _ = stream.write_all(b"SSH-2.0-OpenSSH\r\n");
            }
        });
        assert!(probe_remote_origin(&format!("http://127.0.0.1:{port}")).is_err());
        let _ = server.join();
    }

    #[test]
    fn local_health_check_accepts_only_ok_or_redirect() {
        for (reply, expected) in [
            (&b"HTTP/1.1 200 OK\r\n\r\n"[..], true),
            (&b"HTTP/1.1 302 Found\r\n\r\n"[..], true),
            (&b"HTTP/1.1 503 Service Unavailable\r\n\r\n"[..], false),
        ] {
            let listener = TcpListener::bind("127.0.0.1:0").unwrap();
            let port = listener.local_addr().unwrap().port();
            let body = reply.to_vec();
            let server = thread::spawn(move || {
                if let Ok((mut stream, _)) = listener.accept() {
                    let mut req = [0u8; 256];
                    let _ = stream.read(&mut req);
                    let _ = stream.write_all(&body);
                }
            });
            assert_eq!(check_http_ready(port), expected);
            let _ = server.join();
        }
        assert!(!check_http_ready(find_free_port().unwrap()));
    }
}
