//! How the desktop app starts and stops the penciled server it bundles.

use goc_desktop::{random_hex, Launch, LocalServer, StartContext, StopMethod};
use std::fs;
use std::path::Path;
use std::process::Command;
use std::time::Duration;

const BINARY: &str = if cfg!(windows) {
    "resources/bin/penciled.exe"
} else {
    "resources/bin/penciled"
};

pub struct Penciled;

impl LocalServer for Penciled {
    fn launch(&self, ctx: &StartContext) -> Result<Launch, String> {
        let addr = format!("127.0.0.1:{}", ctx.port);
        // Fresh each launch: the first-run page arrives with it filled in.
        let setup_code = new_setup_code();
        let mut command = Command::new(ctx.resources.file(BINARY)?);
        command
            .arg("serve")
            .arg("--data")
            .arg(ctx.data_dir)
            .args(["--addr", &addr])
            .env("PENCILED_DATA", ctx.data_dir)
            .env("PENCILED_ADDR", &addr)
            .env("PENCILED_SETUP_CODE", &setup_code)
            .env("PENCILED_SETUP_PREFILL", "1");
        // The local address is the public one only while the owner has set
        // none, so a real address is never overridden.
        if config_has_base_url(ctx.data_dir) {
            command.env_remove("PENCILED_BASE_URL");
        } else {
            command.env("PENCILED_BASE_URL", ctx.origin());
        }
        let open_path = if has_owner_password(ctx.data_dir) {
            "/".to_string()
        } else {
            format!("/admin/setup?code={setup_code}")
        };
        Ok(Launch::new(command, open_path))
    }

    /// The first page answers, or sends the browser on to another one.
    fn is_healthy(&self, status: u16) -> bool {
        matches!(status, 200 | 302)
    }

    /// penciled finishes its requests on SIGTERM. On Windows it is ended at
    /// once, as it always was there; its database is safe either way.
    fn stop_method(&self) -> StopMethod {
        StopMethod::Terminate(Duration::from_secs(10))
    }
}

/// True when `config.toml` in `data_dir` sets a non-empty `[server] base_url`.
/// A plain line scan: the file is written by penciled in a fixed layout.
fn config_has_base_url(data_dir: &Path) -> bool {
    let Ok(raw) = fs::read_to_string(data_dir.join("config.toml")) else {
        return false;
    };
    let mut in_server = false;
    for line in raw.lines() {
        let line = line.trim();
        if line.starts_with('[') {
            in_server = line == "[server]";
            continue;
        }
        if !in_server {
            continue;
        }
        if let Some((key, value)) = line.split_once('=') {
            if key.trim() == "base_url" {
                let value = value.split('#').next().unwrap_or("").trim();
                let value = value.trim_matches(|c| c == '"' || c == '\'').trim();
                return !value.is_empty();
            }
        }
    }
    false
}

/// True once first-run setup has set the owner password.
fn has_owner_password(data_dir: &Path) -> bool {
    data_dir.join("secrets").join("admin-password").is_file()
}

/// 80 random bits, in groups a person can read: the page shows it.
fn new_setup_code() -> String {
    [(); 4]
        .map(|()| random_hex(2) + &random_hex(1)[..1])
        .join("-")
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::path::PathBuf;

    fn temp_dir() -> PathBuf {
        let dir = std::env::temp_dir().join(format!("penciled-desktop-{}", random_hex(8)));
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    #[test]
    fn detects_base_url_only_in_the_server_table() {
        let dir = temp_dir();
        assert!(!config_has_base_url(&dir), "no config.toml");
        let cases = [
            ("[business]\nname = \"Shop\"\n", false),
            ("[server]\naddr = \"127.0.0.1:3003\"\n", false),
            ("[server]\nbase_url = \"\"\n", false),
            ("[server]\nbase_url = \"https://book.example.com\"\n", true),
            (
                "[business]\nname = \"x\"\n\n[server]\n  base_url=\"https://a.example\" # live\n",
                true,
            ),
            ("[mail]\nbase_url = \"https://nope.example\"\n", false),
        ];
        for (body, want) in cases {
            fs::write(dir.join("config.toml"), body).unwrap();
            assert_eq!(config_has_base_url(&dir), want, "{body}");
        }
        fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn setup_codes_are_fresh_and_well_formed() {
        let code = new_setup_code();
        assert_ne!(code, new_setup_code());
        let groups: Vec<_> = code.split('-').map(str::len).collect();
        assert_eq!(groups, [5; 4]);
    }
}
