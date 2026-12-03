use levelrail_desktop_core::profile::ProfileStore;
use levelrail_desktop_core::status::StatusTracker;
use std::sync::Mutex;

pub struct AppState {
    pub store: Mutex<ProfileStore>,
    pub tracker: Mutex<StatusTracker>,
    /// Profile chosen in the tray server picker. Session only.
    pub active: Mutex<Option<String>>,
    /// Version string of an update found by the checker, if any.
    pub pending_update: Mutex<Option<String>>,
}
