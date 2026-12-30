#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

//! The Penciled desktop app: what is Penciled's own. The rest is the shell in
//! Lipford-Dutch/goc-desktop-kit.

mod local_server;

use goc_desktop::{Look, PortFile, Shell};

/// Where installed copies keep their port and the server's output. Changing
/// either name would lose them.
const PORT_FILE: PortFile = PortFile::ByDataDir("local-ports.json");
const LOG_FILE: &str = "penciled.log";

fn main() {
    let look = Look {
        name: "Penciled",
        logo_svg: include_str!("look/logo.svg"),
        theme_css: include_str!("look/theme.css"),
        intro:
            "Use the local workspace on this computer, or connect to a self-hosted Penciled server.",
        example_url: "https://penciled.example.org",
        example_name: "Shop bookings",
    };
    let shell = Shell::new(look, local_server::Penciled, PORT_FILE, LOG_FILE);
    goc_desktop::run(tauri::generate_context!(), shell).expect("Penciled could not start");
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Installed copies find their data, and updates find the installed copy,
    /// by these. They must never change.
    #[test]
    fn the_names_an_update_depends_on_are_the_ones_released() {
        let config: serde_json::Value =
            serde_json::from_str(include_str!("../tauri.conf.json")).unwrap();
        assert_eq!(config["identifier"], "com.lipforddutch.penciled");
        assert_eq!(config["productName"], "Penciled");
        assert_eq!(env!("CARGO_PKG_NAME"), "penciled-desktop");
        assert_eq!(PORT_FILE, PortFile::ByDataDir("local-ports.json"));
        assert_eq!(LOG_FILE, "penciled.log");
    }

    #[test]
    fn a_server_s_pages_never_get_the_app_s_commands() {
        let capability: serde_json::Value =
            serde_json::from_str(include_str!("../capabilities/default.json")).unwrap();
        assert_eq!(capability["local"], true);
        assert!(capability.get("remote").is_none());
    }
}
