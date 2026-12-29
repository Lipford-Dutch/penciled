use rand::RngCore;
use serde::{Deserialize, Serialize};
use std::fs;
use std::io::Write;
use std::path::Path;
use url::Url;

pub const LOCAL_PROFILE_ID: &str = "local";
pub const LOCAL_PROFILE_NAME: &str = "Local workspace";
const STORE_VERSION: u32 = 1;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum ServerMode {
    Local,
    Remote,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ServerProfile {
    pub id: String,
    pub name: String,
    pub mode: ServerMode,
    pub url: Option<String>,
}

impl ServerProfile {
    pub fn local() -> Self {
        Self {
            id: LOCAL_PROFILE_ID.to_string(),
            name: LOCAL_PROFILE_NAME.to_string(),
            mode: ServerMode::Local,
            url: None,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct RemoteProfileRecord {
    pub id: String,
    pub name: String,
    pub url: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct ProfileStore {
    #[serde(default = "default_version")]
    pub version: u32,
    #[serde(default = "default_active_profile_id")]
    pub active_profile_id: String,
    #[serde(default)]
    pub remote_profiles: Vec<RemoteProfileRecord>,
    /// Saved servers whose address the rules no longer accept. They are kept,
    /// never connected to, and shown so the owner can correct or remove them.
    #[serde(default, skip_serializing_if = "Vec::is_empty")]
    pub rejected_profiles: Vec<RemoteProfileRecord>,
    /// The active server became one of them and the owner has not chosen
    /// another yet. Saved, so other edits and a restart do not end the wait;
    /// only `select_profile` does.
    #[serde(default, skip_serializing_if = "std::ops::Not::not")]
    pub choice_pending: bool,
}

fn default_version() -> u32 {
    STORE_VERSION
}

fn default_active_profile_id() -> String {
    LOCAL_PROFILE_ID.to_string()
}

impl Default for ProfileStore {
    fn default() -> Self {
        Self {
            version: STORE_VERSION,
            active_profile_id: LOCAL_PROFILE_ID.to_string(),
            remote_profiles: Vec::new(),
            rejected_profiles: Vec::new(),
            choice_pending: false,
        }
    }
}

/// Validates and normalizes a remote penciled server origin.
///
/// Rules:
/// - Must be an `https://` origin, OR `http://localhost` / `http://127.0.0.1` for local dev.
/// - Origin-only: no credentials (`user:pass@`), no non-root path, no query, no fragment.
/// - Normalized to canonical `scheme://host[:port]` without a trailing slash.
pub fn validate_and_normalize_origin(raw: &str) -> Result<String, String> {
    let trimmed = raw.trim();
    if trimmed.is_empty() {
        return Err("Enter a server URL (for example, https://penciled.example.org).".to_string());
    }

    let bad_url = || {
        "Enter a valid URL starting with https:// (for example, https://penciled.example.org)."
            .to_string()
    };
    // Check the spelling before URL parsing folds away dot segments and
    // treats backslashes as separators or numeric aliases as IPv4 addresses.
    let (_, authority) = trimmed.split_once("://").ok_or_else(bad_url)?;
    let authority = authority.strip_suffix('/').unwrap_or(authority);
    if authority.is_empty() || authority.contains('\\') || trimmed.contains(char::is_control) {
        return Err(bad_url());
    }

    let parsed = Url::parse(trimmed).map_err(|_| bad_url())?;

    let scheme = parsed.scheme();
    if scheme != "https" && scheme != "http" {
        return Err(
            "Only https:// URLs (or http://localhost / http://127.0.0.1 for local dev) are allowed."
                .to_string(),
        );
    }

    if !parsed.username().is_empty() || parsed.password().is_some() || authority.contains('@') {
        return Err(
            "Do not include a username or password in the server URL. Sign in on the server's login page instead."
                .to_string(),
        );
    }

    let host = parsed
        .host_str()
        .ok_or_else(|| "Server URL must include a hostname.".to_string())?;

    // A trailing dot names the same host.
    if host.trim_end_matches('.') == "tauri.localhost" {
        return Err("This hostname is reserved for the desktop app.".to_string());
    }

    if scheme == "http" {
        // The host as typed, so 127.1 or 2130706433 does not pass as 127.0.0.1.
        let lower_host = authority
            .split(':')
            .next()
            .unwrap_or_default()
            .to_ascii_lowercase();
        if lower_host != "localhost" && lower_host != "127.0.0.1" {
            return Err(
                "Remote servers must use https:// (http:// is only allowed for localhost or 127.0.0.1)."
                    .to_string(),
            );
        }
    }

    if (parsed.path() != "" && parsed.path() != "/") || authority.contains('/') {
        return Err(
            "Enter the server origin only, without a path (for example, https://penciled.example.org)."
                .to_string(),
        );
    }

    if parsed.query().is_some() {
        return Err("Server URL must not include a query string.".to_string());
    }

    if parsed.fragment().is_some() {
        return Err("Server URL must not include a URL fragment (#...).".to_string());
    }

    // url::Url normalizes scheme and ASCII host to lowercase and omits default ports via port().
    let canonical = match parsed.port() {
        Some(port) => format!("{scheme}://{host}:{port}"),
        None => format!("{scheme}://{host}"),
    };

    Ok(canonical)
}

/// Extracts the canonical `scheme://host[:port]` origin from an http(s) URL.
pub fn canonical_http_origin(url: &Url) -> Option<String> {
    let scheme = url.scheme();
    if scheme != "http" && scheme != "https" {
        return None;
    }
    if !url.username().is_empty() || url.password().is_some() {
        return None;
    }
    let host = url.host_str()?;
    Some(match url.port() {
        Some(port) => format!("{scheme}://{host}:{port}"),
        None => format!("{scheme}://{host}"),
    })
}

/// Returns true if `url` is one of Tauri's built-in bundled UI origins.
pub fn is_bundled_ui_url(url: &Url) -> bool {
    if !url.username().is_empty() || url.password().is_some() || url.port().is_some() {
        return false;
    }
    match url.scheme() {
        "tauri" => url.host_str() == Some("localhost"),
        "http" | "https" => url.host_str() == Some("tauri.localhost"),
        _ => false,
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum NavigationDecision {
    AllowInWebview,
    OpenExternal,
    Block,
}

/// Decides whether the main webview may navigate to `target`.
///
/// - Built-in Tauri UI origins are always allowed so the launcher/switcher works.
/// - `http`/`https` URLs without embedded credentials matching `allowed_app_origin`
///   stay inside the webview.
/// - Other `http`/`https` URLs without embedded credentials open in the system browser.
/// - All other schemes (`javascript:`, `file:`, `data:`, `ftp:`, etc.) or URLs with
///   embedded credentials are blocked.
pub fn evaluate_navigation(target: &Url, allowed_app_origin: Option<&str>) -> NavigationDecision {
    if is_bundled_ui_url(target) {
        return NavigationDecision::AllowInWebview;
    }

    let scheme = target.scheme();
    if scheme != "http" && scheme != "https" {
        return NavigationDecision::Block;
    }

    if !target.username().is_empty() || target.password().is_some() {
        return NavigationDecision::Block;
    }

    let Some(target_origin) = canonical_http_origin(target) else {
        return NavigationDecision::Block;
    };

    if let Some(allowed) = allowed_app_origin {
        if target_origin == allowed {
            return NavigationDecision::AllowInWebview;
        }
    }

    NavigationDecision::OpenExternal
}

fn generate_profile_id() -> String {
    let mut bytes = [0u8; 8];
    rand::thread_rng().fill_bytes(&mut bytes);
    let mut hex = String::with_capacity(16);
    for b in bytes {
        use std::fmt::Write as _;
        let _ = write!(&mut hex, "{b:02x}");
    }
    format!("remote-{hex}")
}

fn normalize_profile_name(raw_name: &str, canonical_origin: &str) -> String {
    let trimmed = raw_name.trim();
    if !trimmed.is_empty() {
        return trimmed.to_string();
    }
    Url::parse(canonical_origin)
        .ok()
        .and_then(|u| {
            u.host_str().map(|host| match u.port() {
                Some(port) => format!("{host}:{port}"),
                None => host.to_string(),
            })
        })
        .unwrap_or_else(|| canonical_origin.to_string())
}

impl ProfileStore {
    pub fn load(path: &Path) -> Self {
        let Ok(raw) = fs::read_to_string(path) else {
            return Self::default();
        };
        let Ok(mut store) = serde_json::from_str::<Self>(&raw) else {
            return Self::default();
        };

        // Sanitize loaded remote profiles: drop reserved, empty or repeated
        // IDs and set servers with an address that is not accepted aside.
        let mut seen_ids = std::collections::HashSet::new();
        let mut seen_urls = std::collections::HashSet::new();
        let mut valid_remotes = Vec::new();

        let mut rejected = Vec::new();
        let rejected_before = std::mem::take(&mut store.rejected_profiles);

        for rec in store.remote_profiles.drain(..).chain(rejected_before) {
            let id = rec.id.trim().to_string();
            if id.is_empty() || id == LOCAL_PROFILE_ID || !seen_ids.insert(id.clone()) {
                continue;
            }
            let Ok(canonical_url) = validate_and_normalize_origin(&rec.url) else {
                rejected.push(RemoteProfileRecord { id, ..rec });
                continue;
            };
            if !seen_urls.insert(canonical_url.clone()) {
                continue;
            }
            let name = normalize_profile_name(&rec.name, &canonical_url);
            valid_remotes.push(RemoteProfileRecord {
                id,
                name,
                url: canonical_url,
            });
        }
        store.remote_profiles = valid_remotes;
        store.choice_pending |= rejected.iter().any(|p| p.id == store.active_profile_id);
        store.rejected_profiles = rejected;
        store.version = STORE_VERSION;

        // Guarantee active_profile_id refers to an existing profile, else fall back to Local.
        if store.active_profile_id != LOCAL_PROFILE_ID
            && !store
                .remote_profiles
                .iter()
                .any(|p| p.id == store.active_profile_id)
        {
            store.active_profile_id = LOCAL_PROFILE_ID.to_string();
        }

        store
    }

    pub fn save(&self, path: &Path) -> Result<(), String> {
        if let Some(parent) = path.parent() {
            fs::create_dir_all(parent)
                .map_err(|e| format!("failed creating config directory: {e}"))?;
        }
        let json = serde_json::to_string_pretty(self)
            .map_err(|e| format!("failed serializing server profiles: {e}"))?;
        // A new file each time, private from the start: a fixed name could
        // already be there, as a link or with looser permissions.
        let tmp_path = path.with_extension(generate_profile_id());
        let mut options = fs::OpenOptions::new();
        options.write(true).create_new(true);
        #[cfg(unix)]
        {
            use std::os::unix::fs::OpenOptionsExt;
            options.mode(0o600);
        }
        let written = options
            .open(&tmp_path)
            .and_then(|mut file| file.write_all(json.as_bytes()))
            .and_then(|()| fs::rename(&tmp_path, path));
        if let Err(e) = written {
            let _ = fs::remove_file(&tmp_path);
            return Err(format!("failed saving server profiles: {e}"));
        }
        Ok(())
    }

    pub fn all_profiles(&self) -> Vec<ServerProfile> {
        let mut list = Vec::with_capacity(1 + self.remote_profiles.len());
        list.push(ServerProfile::local());
        for rec in &self.remote_profiles {
            list.push(ServerProfile {
                id: rec.id.clone(),
                name: rec.name.clone(),
                mode: ServerMode::Remote,
                url: Some(rec.url.clone()),
            });
        }
        list
    }

    pub fn find_profile(&self, id: &str) -> Option<ServerProfile> {
        if id == LOCAL_PROFILE_ID {
            return Some(ServerProfile::local());
        }
        self.remote_profiles
            .iter()
            .find(|p| p.id == id)
            .map(|rec| ServerProfile {
                id: rec.id.clone(),
                name: rec.name.clone(),
                mode: ServerMode::Remote,
                url: Some(rec.url.clone()),
            })
    }

    pub fn active_profile(&self) -> ServerProfile {
        self.find_profile(&self.active_profile_id)
            .unwrap_or_else(ServerProfile::local)
    }

    /// The server to open when the app starts, or `None` while the owner has
    /// still to choose one.
    pub fn startup_profile(&self) -> Option<ServerProfile> {
        (!self.choice_pending).then(|| self.active_profile())
    }

    pub fn select_profile(&mut self, id: &str) -> Result<ServerProfile, String> {
        let profile = self
            .find_profile(id)
            .ok_or_else(|| format!("Server profile '{id}' was not found."))?;
        self.active_profile_id = profile.id.clone();
        self.choice_pending = false;
        Ok(profile)
    }

    pub fn add_remote(&mut self, name: &str, raw_url: &str) -> Result<ServerProfile, String> {
        let canonical_url = validate_and_normalize_origin(raw_url)?;
        if self.remote_profiles.iter().any(|p| p.url == canonical_url) {
            return Err(format!("A profile for {canonical_url} already exists."));
        }
        let clean_name = normalize_profile_name(name, &canonical_url);
        let rec = RemoteProfileRecord {
            id: generate_profile_id(),
            name: clean_name,
            url: canonical_url,
        };
        let profile = ServerProfile {
            id: rec.id.clone(),
            name: rec.name.clone(),
            mode: ServerMode::Remote,
            url: Some(rec.url.clone()),
        };
        self.remote_profiles.push(rec);
        Ok(profile)
    }

    pub fn update_remote(
        &mut self,
        id: &str,
        name: &str,
        raw_url: &str,
    ) -> Result<ServerProfile, String> {
        if id == LOCAL_PROFILE_ID {
            return Err("The built-in local workspace cannot be edited.".to_string());
        }
        let canonical_url = validate_and_normalize_origin(raw_url)?;
        if self
            .remote_profiles
            .iter()
            .any(|p| p.id != id && p.url == canonical_url)
        {
            return Err(format!("Another profile already uses {canonical_url}."));
        }
        // A corrected address makes a rejected server an ordinary one again.
        if let Some(i) = self.rejected_profiles.iter().position(|p| p.id == id) {
            self.remote_profiles.push(self.rejected_profiles.remove(i));
        }
        let rec = self
            .remote_profiles
            .iter_mut()
            .find(|p| p.id == id)
            .ok_or_else(|| format!("Server profile '{id}' was not found."))?;
        rec.name = normalize_profile_name(name, &canonical_url);
        rec.url = canonical_url;
        Ok(ServerProfile {
            id: rec.id.clone(),
            name: rec.name.clone(),
            mode: ServerMode::Remote,
            url: Some(rec.url.clone()),
        })
    }

    /// Removes a remote profile and saves the rest to `path`. When the save
    /// fails the profile stays, so the caller can report it and try again.
    pub fn remove_remote_and_save(&mut self, id: &str, path: &Path) -> Result<bool, String> {
        let mut next = self.clone();
        let was_active = next.remove_remote(id)?;
        next.save(path)?;
        *self = next;
        Ok(was_active)
    }

    /// Removes a remote profile. Returns `Ok(true)` if the removed profile was active
    /// (in which case `active_profile_id` falls back to `local`).
    pub fn remove_remote(&mut self, id: &str) -> Result<bool, String> {
        if id == LOCAL_PROFILE_ID {
            return Err("The built-in local workspace cannot be removed.".to_string());
        }
        let count = |s: &Self| s.remote_profiles.len() + s.rejected_profiles.len();
        let before = count(self);
        self.remote_profiles.retain(|p| p.id != id);
        self.rejected_profiles.retain(|p| p.id != id);
        if count(self) == before {
            return Err(format!("Server profile '{id}' was not found."));
        }
        let was_active = self.active_profile_id == id;
        if was_active {
            self.active_profile_id = LOCAL_PROFILE_ID.to_string();
        }
        Ok(was_active)
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RuntimeSnapshot {
    pub local_port: Option<u16>,
    pub active_origin: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum SwitchPlan {
    /// Reuse the already-running local penciled server on `port`.
    ReuseLocal { port: u16, origin: String },
    /// Start the bundled local penciled server on loopback.
    StartLocal,
    /// Stop the local penciled server (if running) and connect to the remote origin.
    ConnectRemote {
        stop_local: bool,
        origin: String,
        profile_name: String,
    },
}

/// Computes the lifecycle transition for activating `target`.
pub fn plan_switch(
    runtime: &RuntimeSnapshot,
    target: &ServerProfile,
    local_is_healthy: bool,
) -> Result<SwitchPlan, String> {
    match target.mode {
        ServerMode::Local => {
            if let Some(port) = runtime.local_port {
                if local_is_healthy {
                    return Ok(SwitchPlan::ReuseLocal {
                        port,
                        origin: format!("http://127.0.0.1:{port}"),
                    });
                }
            }
            Ok(SwitchPlan::StartLocal)
        }
        ServerMode::Remote => {
            let raw = target
                .url
                .as_deref()
                .ok_or_else(|| "Remote profile is missing a server URL.".to_string())?;
            let origin = validate_and_normalize_origin(raw)?;
            Ok(SwitchPlan::ConnectRemote {
                stop_local: runtime.local_port.is_some(),
                origin,
                profile_name: target.name.clone(),
            })
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::env;

    fn temp_config_path(label: &str) -> std::path::PathBuf {
        let mut bytes = [0u8; 6];
        rand::thread_rng().fill_bytes(&mut bytes);
        let mut suffix = String::new();
        for b in bytes {
            use std::fmt::Write as _;
            let _ = write!(&mut suffix, "{b:02x}");
        }
        env::temp_dir()
            .join(format!("penciled-desktop-test-{label}-{suffix}"))
            .join("server-profiles.json")
    }

    #[test]
    fn default_store_selects_local_workspace() {
        let path = temp_config_path("missing");
        let store = ProfileStore::load(&path);
        assert_eq!(store.active_profile_id, LOCAL_PROFILE_ID);
        let active = store.active_profile();
        assert_eq!(active.id, LOCAL_PROFILE_ID);
        assert_eq!(active.name, LOCAL_PROFILE_NAME);
        assert_eq!(active.mode, ServerMode::Local);
        assert_eq!(active.url, None);
        assert_eq!(store.all_profiles().len(), 1);
    }

    #[test]
    fn validates_and_normalizes_origins() {
        assert_eq!(
            validate_and_normalize_origin("https://penciled.example.org").unwrap(),
            "https://penciled.example.org"
        );
        assert_eq!(
            validate_and_normalize_origin("  HTTPS://Penciled.Example.ORG/  ").unwrap(),
            "https://penciled.example.org"
        );
        assert_eq!(
            validate_and_normalize_origin("https://penciled.example.org:443/").unwrap(),
            "https://penciled.example.org"
        );
        assert_eq!(
            validate_and_normalize_origin("https://penciled.example.org:8443/").unwrap(),
            "https://penciled.example.org:8443"
        );
        assert_eq!(
            validate_and_normalize_origin("http://localhost:3003/").unwrap(),
            "http://localhost:3003"
        );
        assert_eq!(
            validate_and_normalize_origin("http://127.0.0.1:3003").unwrap(),
            "http://127.0.0.1:3003"
        );
        assert_eq!(
            validate_and_normalize_origin("http://localhost:80").unwrap(),
            "http://localhost"
        );
    }

    #[test]
    fn rejects_invalid_or_unsafe_urls() {
        let bad = [
            "",
            "   ",
            "penciled.example.org",
            "http://penciled.example.org",
            "http://192.168.1.50:3003",
            "javascript:alert(1)",
            "file:///etc/passwd",
            "data:text/html,<script>alert(1)</script>",
            "ftp://penciled.example.org",
            "tauri://localhost",
            "https://user:pass@penciled.example.org",
            "https://user@penciled.example.org",
            "https://penciled.example.org/admin",
            "https://penciled.example.org/admin/day",
            "https://penciled.example.org/?next=/admin",
            "https://penciled.example.org/#section",
            "http://localhost:3003/admin",
            "http://127.0.0.1:3003?a=1",
        ];
        for input in bad {
            assert!(
                validate_and_normalize_origin(input).is_err(),
                "expected '{input}' to be rejected"
            );
        }
    }

    #[test]
    fn persistence_round_trip_and_crud() {
        let path = temp_config_path("crud");
        let mut store = ProfileStore::default();

        let added = store
            .add_remote("Shop bookings", "https://penciled.example.org/")
            .unwrap();
        assert_eq!(added.name, "Shop bookings");
        assert_eq!(added.url.as_deref(), Some("https://penciled.example.org"));
        assert_eq!(added.mode, ServerMode::Remote);

        // Duplicate origin is rejected.
        assert!(store
            .add_remote("Duplicate", "https://PENCILED.EXAMPLE.ORG")
            .is_err());

        // Blank name falls back to hostname.
        let dev = store.add_remote("   ", "http://localhost:3003").unwrap();
        assert_eq!(dev.name, "localhost:3003");

        // Select remote profile and save.
        store.select_profile(&added.id).unwrap();
        store.save(&path).unwrap();

        // Reload from disk.
        let mut reloaded = ProfileStore::load(&path);
        assert_eq!(reloaded.active_profile_id, added.id);
        assert_eq!(reloaded.all_profiles().len(), 3);
        assert_eq!(
            reloaded.active_profile().url.as_deref(),
            Some("https://penciled.example.org")
        );

        // Edit remote profile.
        let updated = reloaded
            .update_remote(
                &added.id,
                "Shop bookings (prod)",
                "https://penciled.example.org:8443",
            )
            .unwrap();
        assert_eq!(updated.name, "Shop bookings (prod)");
        assert_eq!(
            updated.url.as_deref(),
            Some("https://penciled.example.org:8443")
        );

        // Built-in local profile cannot be edited or removed.
        assert!(reloaded
            .update_remote(LOCAL_PROFILE_ID, "Renamed", "https://example.com")
            .is_err());
        assert!(reloaded.remove_remote(LOCAL_PROFILE_ID).is_err());

        // Removing the active remote profile falls back to Local workspace.
        let was_active = reloaded.remove_remote(&added.id).unwrap();
        assert!(was_active);
        assert_eq!(reloaded.active_profile_id, LOCAL_PROFILE_ID);
        assert_eq!(reloaded.active_profile().mode, ServerMode::Local);

        // Cleanup temp dir.
        if let Some(parent) = path.parent() {
            let _ = fs::remove_dir_all(parent);
        }
    }

    #[test]
    fn corrupt_or_invalid_persisted_file_falls_back_safely() {
        let path = temp_config_path("corrupt");
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        fs::write(&path, "{ not valid json").unwrap();
        let store = ProfileStore::load(&path);
        assert_eq!(store.active_profile_id, LOCAL_PROFILE_ID);
        assert!(store.remote_profiles.is_empty());

        // Valid JSON with an unsafe URL and dangling active_profile_id.
        fs::write(
            &path,
            r#"{
                "version": 1,
                "active_profile_id": "remote-bad",
                "remote_profiles": [
                    {"id": "remote-bad", "name": "Bad", "url": "javascript:alert(1)"},
                    {"id": "remote-good", "name": "Good", "url": "https://penciled.example.org/"}
                ]
            }"#,
        )
        .unwrap();
        let sanitized = ProfileStore::load(&path);
        assert_eq!(sanitized.active_profile_id, LOCAL_PROFILE_ID);
        assert_eq!(sanitized.remote_profiles.len(), 1);
        assert_eq!(
            sanitized.remote_profiles[0].url,
            "https://penciled.example.org"
        );

        if let Some(parent) = path.parent() {
            let _ = fs::remove_dir_all(parent);
        }
    }

    #[test]
    fn navigation_policy_enforces_active_origin_and_opens_external() {
        let allowed = Some("https://penciled.example.org");

        assert_eq!(
            evaluate_navigation(
                &Url::parse("tauri://localhost/index.html").unwrap(),
                allowed
            ),
            NavigationDecision::AllowInWebview
        );
        assert_eq!(
            evaluate_navigation(
                &Url::parse("http://tauri.localhost/index.html").unwrap(),
                allowed
            ),
            NavigationDecision::AllowInWebview
        );
        assert_eq!(
            evaluate_navigation(
                &Url::parse("https://penciled.example.org/admin/day").unwrap(),
                allowed
            ),
            NavigationDecision::AllowInWebview
        );
        assert_eq!(
            evaluate_navigation(
                &Url::parse("https://github.com/Lipford-Dutch/penciled").unwrap(),
                allowed
            ),
            NavigationDecision::OpenExternal
        );
        assert_eq!(
            evaluate_navigation(
                &Url::parse("http://penciled.example.org/").unwrap(),
                allowed
            ),
            NavigationDecision::OpenExternal
        );
        assert_eq!(
            evaluate_navigation(&Url::parse("javascript:alert(1)").unwrap(), allowed),
            NavigationDecision::Block
        );
        assert_eq!(
            evaluate_navigation(&Url::parse("file:///etc/passwd").unwrap(), allowed),
            NavigationDecision::Block
        );
        assert_eq!(
            evaluate_navigation(
                &Url::parse("https://user:pass@penciled.example.org/").unwrap(),
                allowed
            ),
            NavigationDecision::Block
        );
    }

    #[test]
    fn switch_plan_transitions() {
        let local = ServerProfile::local();
        let remote = ServerProfile {
            id: "remote-1".to_string(),
            name: "Shop bookings".to_string(),
            mode: ServerMode::Remote,
            url: Some("https://penciled.example.org".to_string()),
        };

        // Initial launch to local: starts local server.
        let empty = RuntimeSnapshot {
            local_port: None,
            active_origin: None,
        };
        assert_eq!(
            plan_switch(&empty, &local, false).unwrap(),
            SwitchPlan::StartLocal
        );

        // Local running -> Remote: stops local server and connects to remote.
        let running_local = RuntimeSnapshot {
            local_port: Some(41234),
            active_origin: Some("http://127.0.0.1:41234".to_string()),
        };
        assert_eq!(
            plan_switch(&running_local, &remote, true).unwrap(),
            SwitchPlan::ConnectRemote {
                stop_local: true,
                origin: "https://penciled.example.org".to_string(),
                profile_name: "Shop bookings".to_string(),
            }
        );

        // Local running -> Local healthy: reuses existing local server.
        assert_eq!(
            plan_switch(&running_local, &local, true).unwrap(),
            SwitchPlan::ReuseLocal {
                port: 41234,
                origin: "http://127.0.0.1:41234".to_string(),
            }
        );

        // Remote -> Local: starts local server.
        let on_remote = RuntimeSnapshot {
            local_port: None,
            active_origin: Some("https://penciled.example.org".to_string()),
        };
        assert_eq!(
            plan_switch(&on_remote, &local, false).unwrap(),
            SwitchPlan::StartLocal
        );
    }

    #[cfg(unix)]
    #[test]
    fn saved_profile_file_is_owner_only() {
        use std::os::unix::fs::PermissionsExt;
        let path = temp_config_path("perms");
        let mut store = ProfileStore::default();
        store
            .add_remote("Shop bookings", "https://penciled.example.org")
            .unwrap();
        store.save(&path).unwrap();
        let mode = fs::metadata(&path).unwrap().permissions().mode() & 0o777;
        assert_eq!(mode, 0o600);
        if let Some(parent) = path.parent() {
            let _ = fs::remove_dir_all(parent);
        }
    }

    #[test]
    fn navigation_without_active_origin_keeps_only_bundled_ui() {
        assert_eq!(
            evaluate_navigation(
                &Url::parse("tauri://localhost/index.html?view=switcher").unwrap(),
                None
            ),
            NavigationDecision::AllowInWebview
        );
        assert_eq!(
            evaluate_navigation(&Url::parse("http://127.0.0.1:3003/").unwrap(), None),
            NavigationDecision::OpenExternal
        );
        assert_eq!(
            evaluate_navigation(&Url::parse("data:text/html,hi").unwrap(), None),
            NavigationDecision::Block
        );
        assert_eq!(
            evaluate_navigation(&Url::parse("ftp://penciled.example.org/").unwrap(), None),
            NavigationDecision::Block
        );
        // A different port on the same host is a different origin.
        assert_eq!(
            evaluate_navigation(
                &Url::parse("http://127.0.0.1:3004/").unwrap(),
                Some("http://127.0.0.1:3003")
            ),
            NavigationDecision::OpenExternal
        );
        // The bundled UI host is only trusted on its own scheme/host pair.
        assert_eq!(
            evaluate_navigation(&Url::parse("https://localhost/").unwrap(), None),
            NavigationDecision::OpenExternal
        );
    }

    #[test]
    fn switch_plan_remote_to_remote_and_errors() {
        let other = ServerProfile {
            id: "remote-2".to_string(),
            name: "Other".to_string(),
            mode: ServerMode::Remote,
            url: Some("https://bookings.example.net:8443/".to_string()),
        };
        let on_remote = RuntimeSnapshot {
            local_port: None,
            active_origin: Some("https://penciled.example.org".to_string()),
        };
        assert_eq!(
            plan_switch(&on_remote, &other, false).unwrap(),
            SwitchPlan::ConnectRemote {
                stop_local: false,
                origin: "https://bookings.example.net:8443".to_string(),
                profile_name: "Other".to_string(),
            }
        );

        // Local port recorded but unhealthy: start a fresh local server.
        let stale_local = RuntimeSnapshot {
            local_port: Some(41234),
            active_origin: None,
        };
        assert_eq!(
            plan_switch(&stale_local, &ServerProfile::local(), false).unwrap(),
            SwitchPlan::StartLocal
        );

        let missing_url = ServerProfile {
            url: None,
            ..other.clone()
        };
        assert!(plan_switch(&on_remote, &missing_url, false).is_err());

        let unsafe_url = ServerProfile {
            url: Some("javascript:alert(1)".to_string()),
            ..other
        };
        assert!(plan_switch(&on_remote, &unsafe_url, false).is_err());
    }

    #[test]
    fn rejects_disguised_paths_and_reserved_origins() {
        for input in [
            "https://example.org/a/..",
            "https://example.org/%2e",
            "https://example.org\\admin",
            "https://exam\tple.org",
            "https://@example.org",
            "https:example.org",
            "https://tauri.localhost",
            "https://TAURI.localhost/",
            "https://TAURI.localhost./",
            "http://127.1",
            "http://2130706433",
        ] {
            assert!(validate_and_normalize_origin(input).is_err(), "{input}");
        }
        for input in [
            "tauri://user@localhost",
            "https://user@tauri.localhost",
            "tauri://localhost:123",
            "about:blank",
        ] {
            assert_eq!(
                evaluate_navigation(&Url::parse(input).unwrap(), None),
                NavigationDecision::Block,
                "{input}"
            );
        }
        // A port makes it some other local server, not the bundled UI.
        assert_eq!(
            evaluate_navigation(&Url::parse("http://tauri.localhost:8080/").unwrap(), None),
            NavigationDecision::OpenExternal
        );
        for input in ["tauri://localhost/index.html", "http://tauri.localhost/"] {
            assert!(is_bundled_ui_url(&Url::parse(input).unwrap()), "{input}");
        }
    }

    #[cfg(unix)]
    #[test]
    fn save_does_not_follow_a_planted_temp_link() {
        use std::os::unix::fs::{symlink, PermissionsExt};
        let path = temp_config_path("planted-link");
        let dir = path.parent().unwrap().to_path_buf();
        fs::create_dir_all(&dir).unwrap();
        let victim = dir.join("victim");
        fs::write(&victim, "keep me").unwrap();
        symlink(&victim, path.with_extension("json.tmp")).unwrap();

        ProfileStore::default().save(&path).unwrap();

        assert_eq!(fs::read_to_string(&victim).unwrap(), "keep me");
        let meta = fs::symlink_metadata(&path).unwrap();
        assert!(meta.is_file());
        assert_eq!(meta.permissions().mode() & 0o777, 0o600);
        let _ = fs::remove_dir_all(&dir);
    }

    #[test]
    fn failed_remove_keeps_the_profile_for_another_try() {
        let path = temp_config_path("failed-remove");
        let dir = path.parent().unwrap().to_path_buf();
        fs::create_dir_all(&dir).unwrap();
        let mut store = ProfileStore::default();
        let id = store
            .add_remote("Shop", "https://shop.example.org")
            .unwrap()
            .id;

        // A folder where the file goes makes the save fail.
        let blocked = dir.join("blocked");
        fs::create_dir_all(blocked.join("keep")).unwrap();
        assert!(store.remove_remote_and_save(&id, &blocked).is_err());
        assert!(store.find_profile(&id).is_some());
        assert_eq!(fs::read_dir(&dir).unwrap().count(), 1, "temp file left");

        assert_eq!(store.remove_remote_and_save(&id, &path), Ok(false));
        assert!(ProfileStore::load(&path).find_profile(&id).is_none());
        let _ = fs::remove_dir_all(&dir);
    }

    // A file saved by a version with looser address rules.
    #[test]
    fn upgrade_keeps_servers_whose_address_is_no_longer_accepted() {
        let path = temp_config_path("upgrade");
        fs::create_dir_all(path.parent().unwrap()).unwrap();
        fs::write(
            &path,
            r#"{"version": 1, "active_profile_id": "remote-old", "remote_profiles": [
                {"id": "remote-ok", "name": "Good", "url": "https://penciled.example.org"},
                {"id": "remote-old", "name": "Shop", "url": "https://tauri.localhost"}
            ]}"#,
        )
        .unwrap();

        let mut store = ProfileStore::load(&path);
        assert_eq!(store.startup_profile(), None);
        assert_eq!(store.active_profile().id, LOCAL_PROFILE_ID);
        assert_eq!(store.rejected_profiles.len(), 1);
        assert_eq!(store.rejected_profiles[0].name, "Shop");
        assert!(
            store.select_profile("remote-old").is_err(),
            "connects to it"
        );

        // Choosing another server and saving does not lose it.
        store.select_profile("remote-ok").unwrap();
        store.save(&path).unwrap();
        let mut store = ProfileStore::load(&path);
        assert_eq!(store.startup_profile().unwrap().id, "remote-ok");
        assert_eq!(store.active_profile().id, "remote-ok");
        assert_eq!(store.rejected_profiles[0].url, "https://tauri.localhost");

        // It stays set aside until its address is one the rules accept.
        assert!(store
            .update_remote("remote-old", "Shop", "https://tauri.localhost")
            .is_err());
        assert_eq!(store.rejected_profiles.len(), 1);
        let mut removed = store.clone();
        assert_eq!(removed.remove_remote("remote-old"), Ok(false));
        assert!(removed.rejected_profiles.is_empty());
        store
            .update_remote("remote-old", "Shop", "https://shop.example.org")
            .unwrap();
        assert!(store.rejected_profiles.is_empty());
        assert!(store.select_profile("remote-old").is_ok());
        let _ = fs::remove_dir_all(path.parent().unwrap());
    }

    // Any save that is not a choice of server leaves the choice open, however
    // often the app restarts, so Local never starts unasked.
    #[test]
    fn a_pending_choice_survives_other_edits_and_restarts() {
        type Change = fn(&mut ProfileStore);
        let changes: [(&str, Change); 4] = [
            ("save only", |_| {}),
            ("add", |s| {
                s.add_remote("Other", "https://other.example.org").unwrap();
            }),
            ("edit", |s| {
                s.update_remote("remote-old", "Shop", "https://shop.example.org")
                    .unwrap();
            }),
            ("remove", |s| {
                s.remove_remote("remote-old").unwrap();
            }),
        ];
        for (what, change) in changes {
            let path = temp_config_path("pending");
            fs::create_dir_all(path.parent().unwrap()).unwrap();
            fs::write(
                &path,
                r#"{"version": 1, "active_profile_id": "remote-old", "remote_profiles": [
                    {"id": "remote-old", "name": "Shop", "url": "https://tauri.localhost."}
                ]}"#,
            )
            .unwrap();
            let mut store = ProfileStore::load(&path);
            change(&mut store);
            store.save(&path).unwrap();
            for restart in 1..=2 {
                store = ProfileStore::load(&path);
                assert!(store.choice_pending, "{what}, restart {restart}");
                assert_eq!(store.startup_profile(), None, "{what}, restart {restart}");
                store.save(&path).unwrap();
            }

            // Choosing Local is a choice like any other.
            store.select_profile(LOCAL_PROFILE_ID).unwrap();
            store.save(&path).unwrap();
            let store = ProfileStore::load(&path);
            assert_eq!(store.startup_profile(), Some(ServerProfile::local()));
            let _ = fs::remove_dir_all(path.parent().unwrap());
        }
    }
}
