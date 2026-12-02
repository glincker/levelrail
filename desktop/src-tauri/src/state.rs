use levelrail_desktop_core::profile::ProfileStore;
use levelrail_desktop_core::status::StatusTracker;
use std::sync::Mutex;

pub struct AppState {
    pub store: Mutex<ProfileStore>,
    pub tracker: Mutex<StatusTracker>,
}
