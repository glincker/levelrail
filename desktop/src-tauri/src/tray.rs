use crate::state::AppState;
use levelrail_desktop_core::status::Status;
use tauri::image::Image;
use tauri::menu::{Menu, MenuItem, PredefinedMenuItem};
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

fn build_menu(app: &AppHandle) -> tauri::Result<(Menu<tauri::Wry>, Status)> {
    let state = app.state::<AppState>();
    let store = state.store.lock().unwrap();
    let tracker = state.tracker.lock().unwrap();
    let ids: Vec<String> = store.list().iter().map(|p| p.id.clone()).collect();
    let overall = tracker.overall(&ids);

    let menu = Menu::new(app)?;
    menu.append(&MenuItem::with_id(app, "hdr", format!("Levelrail: {}", overall.label()), false, None::<&str>)?)?;
    menu.append(&PredefinedMenuItem::separator(app)?)?;
    for p in store.list() {
        let label = format!("{} ({})", p.name, tracker.get(&p.id).label());
        menu.append(&MenuItem::with_id(app, format!("open:{}", p.id), label, true, None::<&str>)?)?;
    }
    if !store.list().is_empty() {
        menu.append(&PredefinedMenuItem::separator(app)?)?;
    }
    menu.append(&MenuItem::with_id(app, "show", "Profiles...", true, None::<&str>)?)?;
    menu.append(&MenuItem::with_id(app, "refresh", "Refresh now", true, None::<&str>)?)?;
    menu.append(&PredefinedMenuItem::separator(app)?)?;
    menu.append(&MenuItem::with_id(app, "quit", "Quit", true, None::<&str>)?)?;
    Ok((menu, overall))
}

pub fn install(app: &AppHandle) -> tauri::Result<()> {
    let (menu, overall) = build_menu(app)?;
    TrayIconBuilder::with_id(TRAY_ID)
        .icon(icon_for(overall))
        .tooltip(format!("Levelrail: {}", overall.label()))
        .menu(&menu)
        .on_menu_event(|app, event| {
            let id = event.id().as_ref();
            if let Some(pid) = id.strip_prefix("open:") {
                let profile = app.state::<AppState>().store.lock().unwrap().get(pid).cloned();
                if let Some(p) = profile {
                    let _ = crate::window::open_dashboard(app, &p);
                }
                return;
            }
            match id {
                "show" => {
                    if let Some(w) = app.get_webview_window("main") {
                        let _ = w.show();
                        let _ = w.set_focus();
                    }
                }
                "refresh" => {
                    let app = app.clone();
                    tauri::async_runtime::spawn_blocking(move || {
                        crate::commands::refresh(&app);
                    });
                }
                "quit" => app.exit(0),
                _ => {}
            }
        })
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
