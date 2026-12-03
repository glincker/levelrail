use levelrail_desktop_core::nav::is_same_origin;
use levelrail_desktop_core::profile::Profile;
use tauri::{AppHandle, Manager, WebviewUrl, WebviewWindowBuilder};
use tauri_plugin_opener::OpenerExt;
use url::Url;

fn open_external(app: &AppHandle, url: &Url) {
    // Only web links leave the app; custom schemes and files are dropped.
    if matches!(url.scheme(), "http" | "https") {
        let _ = app.opener().open_url(url.as_str(), None::<&str>);
    }
}

/// Opens (or focuses) the dashboard window. The window loads the profile's own origin,
/// has no capability file entry (so no IPC), and cannot navigate elsewhere.
pub fn open_dashboard(app: &AppHandle, profile: &Profile) -> Result<(), String> {
    let target = Url::parse(&profile.origin).map_err(|e| e.to_string())?;
    open_at(app, profile, target)
}

/// Like `open_dashboard`, but a new window starts at `target`, which must be on the profile's origin.
/// `target` may carry the setup code, so it is never logged or put in an error.
pub fn open_at(app: &AppHandle, profile: &Profile, target: Url) -> Result<(), String> {
    if !is_same_origin(&profile.origin, &target) {
        return Err("refusing to open a page outside the server".into());
    }
    let label = format!("dashboard-{}", profile.id);
    if let Some(w) = app.get_webview_window(&label) {
        let _ = w.show();
        return w.set_focus().map_err(|e| e.to_string());
    }
    let origin = profile.origin.clone();
    let nav_app = app.clone();
    let win_app = app.clone();
    WebviewWindowBuilder::new(app, &label, WebviewUrl::External(target))
        .title(format!("Levelrail: {}", profile.name))
        .inner_size(1280.0, 800.0)
        .on_navigation(move |url| {
            if is_same_origin(&origin, url) {
                true
            } else {
                open_external(&nav_app, url);
                false
            }
        })
        .on_new_window(move |url, _features| {
            open_external(&win_app, &url);
            tauri::webview::NewWindowResponse::Deny
        })
        .build()
        .map(|_| ())
        .map_err(|e| e.to_string())
}
