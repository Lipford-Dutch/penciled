//! What the bundled local server needs to stay the same across launches: one
//! port per data folder, the public address only when the owner has none, and
//! a setup code the first-run page can fill in.

use rand::Rng;
use std::collections::BTreeMap;
use std::fs;
use std::net::TcpListener;
use std::path::Path;

/// File name, next to server-profiles.json, of the data folder to port map.
pub const PORTS_FILE: &str = "local-ports.json";

/// Returns the port for `data_dir`: the one stored in `ports_path` when
/// `is_free` says it can be bound, otherwise a new one from `pick`, which is
/// then stored. A store that cannot be read is treated as empty.
pub fn choose_port(
    ports_path: &Path,
    data_dir: &Path,
    is_free: impl Fn(u16) -> bool,
    pick: impl FnOnce() -> Result<u16, String>,
) -> Result<u16, String> {
    let key = data_dir.to_string_lossy().to_string();
    let mut ports: BTreeMap<String, u16> = fs::read_to_string(ports_path)
        .ok()
        .and_then(|raw| serde_json::from_str(&raw).ok())
        .unwrap_or_default();
    if let Some(&port) = ports.get(&key) {
        if port != 0 && is_free(port) {
            return Ok(port);
        }
    }
    let port = pick()?;
    ports.insert(key, port);
    save_ports(ports_path, &ports)?;
    Ok(port)
}

fn save_ports(path: &Path, ports: &BTreeMap<String, u16>) -> Result<(), String> {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent)
            .map_err(|e| format!("failed creating {}: {e}", parent.display()))?;
    }
    let json = serde_json::to_string_pretty(ports)
        .map_err(|e| format!("failed serializing ports: {e}"))?;
    let tmp = path.with_extension("json.tmp");
    fs::write(&tmp, json.as_bytes())
        .map_err(|e| format!("failed writing {}: {e}", tmp.display()))?;
    fs::rename(&tmp, path).map_err(|e| format!("failed saving {}: {e}", path.display()))
}

/// True when 127.0.0.1:`port` can be bound right now.
pub fn port_is_free(port: u16) -> bool {
    TcpListener::bind(("127.0.0.1", port)).is_ok()
}

/// True when `config.toml` in `data_dir` sets a non-empty `[server] base_url`.
/// A plain line scan: the file is written by penciled in a fixed layout.
pub fn config_has_base_url(data_dir: &Path) -> bool {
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
pub fn has_owner_password(data_dir: &Path) -> bool {
    data_dir.join("secrets").join("admin-password").is_file()
}

/// A fresh setup code for this launch: 80 random bits as four groups of
/// lowercase letters and digits.
pub fn new_setup_code() -> String {
    const ALPHABET: &[u8] = b"abcdefghijklmnopqrstuvwxyz234567";
    let mut rng = rand::thread_rng();
    let chars: Vec<char> = (0..16)
        .map(|_| ALPHABET[rng.gen_range(0..ALPHABET.len())] as char)
        .collect();
    chars
        .chunks(4)
        .map(|c| c.iter().collect::<String>())
        .collect::<Vec<_>>()
        .join("-")
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::cell::Cell;
    use std::env;
    use std::path::PathBuf;

    fn temp_dir(label: &str) -> PathBuf {
        let dir = env::temp_dir().join(format!(
            "penciled-desktop-ports-{label}-{}",
            new_setup_code()
        ));
        fs::create_dir_all(&dir).unwrap();
        dir
    }

    #[test]
    fn reuses_the_stored_port_when_free() {
        let dir = temp_dir("reuse");
        let ports = dir.join(PORTS_FILE);
        let data = dir.join("data");
        let first = choose_port(&ports, &data, |_| true, || Ok(41001)).unwrap();
        assert_eq!(first, 41001);
        let picked = Cell::new(false);
        let again = choose_port(
            &ports,
            &data,
            |_| true,
            || {
                picked.set(true);
                Ok(42002)
            },
        )
        .unwrap();
        assert_eq!(again, 41001);
        assert!(!picked.get(), "a free stored port must be reused");
        fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn picks_and_stores_a_new_port_when_taken() {
        let dir = temp_dir("taken");
        let ports = dir.join(PORTS_FILE);
        let data = dir.join("data");
        choose_port(&ports, &data, |_| true, || Ok(41001)).unwrap();
        let next = choose_port(&ports, &data, |p| p != 41001, || Ok(42002)).unwrap();
        assert_eq!(next, 42002);
        let third = choose_port(&ports, &data, |_| true, || Ok(43003)).unwrap();
        assert_eq!(third, 42002, "the new port is stored for next time");
        fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn keeps_one_port_per_data_folder() {
        let dir = temp_dir("folders");
        let ports = dir.join(PORTS_FILE);
        let a = choose_port(&ports, &dir.join("a"), |_| true, || Ok(41001)).unwrap();
        let b = choose_port(&ports, &dir.join("b"), |_| true, || Ok(42002)).unwrap();
        assert_eq!((a, b), (41001, 42002));
        assert_eq!(
            choose_port(&ports, &dir.join("a"), |_| true, || Ok(1)).unwrap(),
            41001
        );
        assert_eq!(
            choose_port(&ports, &dir.join("b"), |_| true, || Ok(1)).unwrap(),
            42002
        );
        fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn a_corrupt_store_is_replaced() {
        let dir = temp_dir("corrupt");
        let ports = dir.join(PORTS_FILE);
        fs::write(&ports, "{ not json").unwrap();
        let port = choose_port(&ports, &dir.join("data"), |_| true, || Ok(41001)).unwrap();
        assert_eq!(port, 41001);
        assert_eq!(
            choose_port(&ports, &dir.join("data"), |_| true, || Ok(1)).unwrap(),
            41001
        );
        fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn detects_base_url_only_in_the_server_table() {
        let dir = temp_dir("config");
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
        let a = new_setup_code();
        let b = new_setup_code();
        assert_ne!(a, b);
        assert_eq!(a.len(), 19);
        assert_eq!(a.split('-').count(), 4);
        assert!(a
            .chars()
            .all(|c| c == '-' || c.is_ascii_lowercase() || c.is_ascii_digit()));
    }
}
