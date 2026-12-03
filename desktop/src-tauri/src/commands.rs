use crate::state::AppState;
use levelrail_desktop_core::config::http_timeout;
use levelrail_desktop_core::explain::{explain, Problem};
use levelrail_desktop_core::health;
use levelrail_desktop_core::onboard;
use levelrail_desktop_core::profile::Profile;
use levelrail_desktop_core::status::Status;
use serde::Serialize;
use tauri::{AppHandle, Manager, State};

#[derive(Serialize)]
pub struct ProfileView {
    #[serde(flatten)]
    profile: Profile,
    status: Status,
}

fn views(state: &AppState) -> Vec<ProfileView> {
    let store = state.store.lock().unwrap();
    let tracker = state.tracker.lock().unwrap();
    store
        .list()
        .iter()
        .map(|p| ProfileView { profile: p.clone(), status: tracker.get(&p.id) })
        .collect()
}

/// Probes one profile, records the result, notifies on a real change, refreshes the tray.
fn probe(app: &AppHandle, profile: &Profile) {
    let status = health::check(&profile.origin, http_timeout());
    let transition = app.state::<AppState>().tracker.lock().unwrap().record(&profile.id, status);
    if let Some(t) = transition {
        crate::notify::status_changed(app, &profile.name, &t);
    }
    crate::tray::update(app);
}

pub fn refresh(app: &AppHandle) {
    let profiles: Vec<Profile> = app.state::<AppState>().store.lock().unwrap().list().to_vec();
    for p in &profiles {
        probe(app, p);
    }
}

#[tauri::command]
pub fn list_profiles(state: State<'_, AppState>) -> Vec<ProfileView> {
    views(&state)
}

#[tauri::command]
pub async fn add_profile(app: AppHandle, name: String, url: String) -> Result<Vec<ProfileView>, Problem> {
    let profile = {
        let state = app.state::<AppState>();
        let mut store = state.store.lock().unwrap();
        store.add(&name, &url).map_err(|e| explain(&e.to_string()))?
    };
    let a = app.clone();
    tauri::async_runtime::spawn_blocking(move || probe(&a, &profile))
        .await
        .map_err(|e| explain(&e.to_string()))?;
    Ok(views(&app.state::<AppState>()))
}

#[tauri::command]
pub fn remove_profile(app: AppHandle, id: String) -> Result<Vec<ProfileView>, String> {
    let state = app.state::<AppState>();
    state.store.lock().unwrap().remove(&id).map_err(|e| e.to_string())?;
    state.tracker.lock().unwrap().forget(&id);
    if let Some(w) = app.get_webview_window(&format!("dashboard-{id}")) {
        let _ = w.close();
    }
    crate::tray::update(&app);
    Ok(views(&state))
}

#[tauri::command]
pub async fn open_dashboard(app: AppHandle, id: String) -> Result<(), Problem> {
    let profile = app
        .state::<AppState>()
        .store
        .lock()
        .unwrap()
        .get(&id)
        .cloned()
        .ok_or_else(|| explain("profile not found"))?;
    open_checked(app, profile).await.map_err(|e| explain(&e))
}

/// Opens the window only for a server that answers; a failed load would be a blank page.
pub async fn open_checked(app: AppHandle, profile: Profile) -> Result<(), String> {
    let origin = profile.origin.clone();
    tauri::async_runtime::spawn_blocking(move || {
        health::probe(&origin, http_timeout()).map_err(|why| format!("{origin} is not reachable: {why}"))?;
        // A saved profile can name the VM address too.
        if let Some(why) = onboard::is_vm_dashboard(&origin).then(|| health::ipv6_block(&origin)).flatten() {
            return Err(why.to_string());
        }
        Ok(())
    })
    .await
    .map_err(|e| e.to_string())??;
    crate::window::open_dashboard(&app, &profile)
}

#[tauri::command]
pub async fn refresh_all(app: AppHandle) -> Result<Vec<ProfileView>, String> {
    let a = app.clone();
    tauri::async_runtime::spawn_blocking(move || refresh(&a))
        .await
        .map_err(|e| e.to_string())?;
    Ok(views(&app.state::<AppState>()))
}
