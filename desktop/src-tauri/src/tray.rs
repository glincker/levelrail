use crate::state::AppState;
use levelrail_desktop_core::status::Status;
use tauri::image::Image;
use levelrail_desktop_core::tray_model::{self, Action, Entry};
use tauri::menu::{CheckMenuItem, Menu, MenuItem, PredefinedMenuItem, Submenu};
use tauri::tray::TrayIconBuilder;
use tauri::{AppHandle, Manager};

const TRAY_ID: &str = "main";

fn icon_for(s: Status) -> Image<'static> {
    let bytes: &[u8] = match s {
        Status::Online => include_bytes!("../icons/tray-online.png"),
        Status::Offline => include_bytes!("../icons/tray-offline.png"),
        Status::Unknown => include_bytes!("../icons/tray-unknown.png"),
    };
    Image::from_bytes(bytes).expect("bundled tray icon is valid png")
}

fn render(app: &AppHandle, entries: &[Entry]) -> tauri::Result<Menu<tauri::Wry>> {
    let menu = Menu::new(app)?;
    for e in entries {
        match e {
            Entry::Separator => menu.append(&PredefinedMenuItem::separator(app)?)?,
            Entry::Header(l) => menu.append(&MenuItem::with_id(app, "hdr", l, false, None::<&str>)?)?,
            Entry::Item { id, label, enabled } => {
                menu.append(&MenuItem::with_id(app, id, label, *enabled, None::<&str>)?)?
            }
            Entry::Check { id, label, checked } => {
                menu.append(&CheckMenuItem::with_id(app, id, label, true, *checked, None::<&str>)?)?
            }
            Entry::Submenu { label, children } => {
                let sub = Submenu::new(app, label, true)?;
                for c in children {
                    if let Entry::Check { id, label, checked } = c {
                        sub.append(&CheckMenuItem::with_id(app, id, label, true, *checked, None::<&str>)?)?;
                    }
                }
                menu.append(&sub)?
            }
        }
    }
    Ok(menu)
}

fn build_menu(app: &AppHandle) -> tauri::Result<(Menu<tauri::Wry>, Status)> {
    let state = app.state::<AppState>();
    let store = state.store.lock().unwrap();
    let tracker = state.tracker.lock().unwrap();
    let active = state.active.lock().unwrap().clone();
    let pending = state.pending_update.lock().unwrap().clone();
    let (entries, overall) = tray_model::build(store.list(), &tracker, active.as_deref(), pending.as_deref());
    Ok((render(app, &entries)?, overall))
}

fn handle(app: &AppHandle, id: &str) {
    match tray_model::parse_action(id) {
        Action::OpenActive => {
            let profile = {
                let state = app.state::<AppState>();
                let store = state.store.lock().unwrap();
                let chosen = state.active.lock().unwrap().clone();
                tray_model::resolve_active(store.list(), chosen.as_deref()).cloned()
            };
            if let Some(p) = profile {
                let app = app.clone();
                tauri::async_runtime::spawn(async move {
                    if let Err(e) = crate::commands::open_checked(app.clone(), p).await {
                        crate::notify::open_failed(&app, levelrail_desktop_core::explain::explain(&e).message);
                    }
                });
            }
        }
        Action::Select(pid) => {
            *app.state::<AppState>().active.lock().unwrap() = Some(pid);
            update(app);
        }
        Action::ShowProfiles => {
            if let Some(w) = app.get_webview_window("main") {
                let _ = w.show();
                let _ = w.set_focus();
            }
        }
        Action::Refresh => {
            let app = app.clone();
            tauri::async_runtime::spawn_blocking(move || crate::commands::refresh(&app));
        }
        Action::InstallUpdate => crate::updater::install(app),
        Action::Quit => app.exit(0),
        Action::Unknown => {}
    }
}

pub fn install(app: &AppHandle) -> tauri::Result<()> {
    let (menu, overall) = build_menu(app)?;
    TrayIconBuilder::with_id(TRAY_ID)
        .icon(icon_for(overall))
        .tooltip(format!("Levelrail: {}", overall.label()))
        .menu(&menu)
        .on_menu_event(|app, event| handle(app, event.id().as_ref()))
        .build(app)?;
    Ok(())
}

/// Re-renders icon, tooltip and menu from current state.
pub fn update(app: &AppHandle) {
    let Ok((menu, overall)) = build_menu(app) else { return };
    if let Some(tray) = app.tray_by_id(TRAY_ID) {
        let _ = tray.set_icon(Some(icon_for(overall)));
        let _ = tray.set_tooltip(Some(format!("Levelrail: {}", overall.label())));
        let _ = tray.set_menu(Some(menu));
    }
}
