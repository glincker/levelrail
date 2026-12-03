use levelrail_desktop_core::status::Transition;
use tauri::AppHandle;
use tauri_plugin_notification::NotificationExt;

/// Stub for later slices: shows one native notification when a profile changes status.
/// Errors are ignored on purpose, a missing permission must never break the tray.
pub fn status_changed(app: &AppHandle, profile_name: &str, t: &Transition) {
    let _ = app
        .notification()
        .builder()
        .title("Levelrail")
        .body(format!("{}: {} to {}", profile_name, t.from.label(), t.to.label()))
        .show();
}

pub fn open_failed(app: &AppHandle, why: &str) {
    let _ = app.notification().builder().title("Levelrail").body(why).show();
}
