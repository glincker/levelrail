//! Plain logic for the desktop shell. No GUI types, so `cargo test` runs anywhere.

pub mod config;
pub mod detect;
pub mod explain;
pub mod health;
pub mod lima;
pub mod local;
pub mod nav;
pub mod onboard;
pub mod ports;
pub mod profile;
pub mod status;
pub mod tray_model;
pub mod update_config;
pub mod url_rules;
