#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod commands;
mod local;
mod notify;
mod state;
mod tray;
mod updater;
mod window;

use levelrail_desktop_core::config::poll_interval;
use levelrail_desktop_core::profile::ProfileStore;
use levelrail_desktop_core::status::StatusTracker;
use state::AppState;
use std::sync::Mutex;
use tauri::{Manager, WindowEvent};

fn main() {
    tauri::Builder::default()
        .plugin(tauri_plugin_notification::init())
        .plugin(tauri_plugin_opener::init())
        .plugin(tauri_plugin_updater::Builder::new().build())
        .setup(|app| {
            let dir = app.path().app_data_dir()?;
            let store = ProfileStore::load(&dir.join("profiles.json"))?;
            app.manage(AppState {
                store: Mutex::new(store),
                tracker: Mutex::new(StatusTracker::default()),
                active: Mutex::new(None),
                pending_update: Mutex::new(None),
            });
            tray::install(app.handle())?;
            updater::start(app.handle());
            let handle = app.handle().clone();
            tauri::async_runtime::spawn_blocking(move || loop {
                commands::refresh(&handle);
                std::thread::sleep(poll_interval());
            });
            let handle = app.handle().clone();
            std::thread::spawn(move || local::watch_isolation(&handle));
            Ok(())
        })
        .on_window_event(|window, event| {
            // Closing the profiles window keeps the tray alive instead of quitting.
            if window.label() == "main" {
                if let WindowEvent::CloseRequested { api, .. } = event {
                    api.prevent_close();
                    let _ = window.hide();
                }
            }
        })
        .invoke_handler(tauri::generate_handler![
            commands::list_profiles,
            commands::add_profile,
            commands::remove_profile,
            commands::open_dashboard,
            commands::refresh_all,
            local::local_status,
            local::local_start,
            local::local_stop,
            local::local_setup,
            local::local_recreate_vm,
            local::local_setup_progress,
            local::local_install_lima,
            local::local_open,
            local::local_reveal_credentials,
            local::local_set_docker_socket,
            local::local_ports,
            local::local_set_ports,
        ])
        .run(tauri::generate_context!())
        .expect("failed to run the Levelrail desktop app");
}
