use crate::state::AppState;
use levelrail_desktop_core::update_config::{self, UpdateConfig};
use tauri::{AppHandle, Manager};
use tauri_plugin_notification::NotificationExt;
use tauri_plugin_updater::UpdaterExt;

fn updater(app: &AppHandle, cfg: &UpdateConfig) -> Option<tauri_plugin_updater::Updater> {
    app.updater_builder()
        .endpoints(vec![cfg.endpoint.clone()])
        .ok()?
        .pubkey(cfg.pubkey.clone())
        .build()
        .ok()
}

async fn check_once(app: &AppHandle, cfg: &UpdateConfig) {
    let Some(u) = updater(app, cfg) else { return };
    // Network or signature errors are ignored here, the next interval retries.
    let Ok(Some(update)) = u.check().await else { return };
    let version = update.version.clone();
    let state = app.state::<AppState>();
    let first = {
        let mut slot = state.pending_update.lock().unwrap();
        let first = slot.as_deref() != Some(version.as_str());
        *slot = Some(version.clone());
        first
    };
    crate::tray::update(app);
    if first {
        let _ = app
            .notification()
            .builder()
            .title("Levelrail")
            .body(format!("Update {version} is available. Use the tray menu to install it."))
            .show();
    }
}

/// Starts the periodic check. Does nothing unless endpoint and public key are configured.
pub fn start(app: &AppHandle) {
    let Some(cfg) = update_config::from_env() else { return };
    let app = app.clone();
    tauri::async_runtime::spawn(async move {
        loop {
            check_once(&app, &cfg).await;
            tokio::time::sleep(cfg.interval).await;
        }
    });
}

/// Downloads, verifies (the plugin checks the signature) and installs the pending update.
pub fn install(app: &AppHandle) {
    let Some(cfg) = update_config::from_env() else { return };
    let app = app.clone();
    tauri::async_runtime::spawn(async move {
        let Some(u) = updater(&app, &cfg) else { return };
        let Ok(Some(update)) = u.check().await else { return };
        if update.download_and_install(|_, _| {}, || {}).await.is_ok() {
            app.restart();
        }
    });
}
