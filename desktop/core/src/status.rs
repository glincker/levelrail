use serde::{Deserialize, Serialize};
use std::collections::HashMap;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Status {
    Online,
    Offline,
    Unknown,
}

impl Status {
    pub fn label(self) -> &'static str {
        match self {
            Status::Online => "Online",
            Status::Offline => "Offline",
            Status::Unknown => "Unknown",
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Transition {
    pub profile_id: String,
    pub from: Status,
    pub to: Status,
}

/// Tracks the last status per profile and reports only real changes, so a flapping
/// poller does not spam notifications.
#[derive(Debug, Default)]
pub struct StatusTracker {
    current: HashMap<String, Status>,
}

impl StatusTracker {
    pub fn get(&self, id: &str) -> Status {
        self.current.get(id).copied().unwrap_or(Status::Unknown)
    }

    pub fn record(&mut self, id: &str, next: Status) -> Option<Transition> {
        let from = self.get(id);
        self.current.insert(id.to_string(), next);
        // The first observation (Unknown to X) is not worth a notification.
        if from == next || from == Status::Unknown {
            return None;
        }
        Some(Transition { profile_id: id.to_string(), from, to: next })
    }

    pub fn forget(&mut self, id: &str) {
        self.current.remove(id);
    }

    /// Worst status across profiles for the tray icon: any offline wins, then unknown.
    pub fn overall(&self, ids: &[String]) -> Status {
        let mut out = Status::Online;
        if ids.is_empty() {
            return Status::Unknown;
        }
        for id in ids {
            match self.get(id) {
                Status::Offline => return Status::Offline,
                Status::Unknown => out = Status::Unknown,
                Status::Online => {}
            }
        }
        out
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn transitions_only_on_change() {
        let mut t = StatusTracker::default();
        assert_eq!(t.get("a"), Status::Unknown);
        assert!(t.record("a", Status::Online).is_none());
        assert!(t.record("a", Status::Online).is_none());
        let tr = t.record("a", Status::Offline).unwrap();
        assert_eq!((tr.from, tr.to), (Status::Online, Status::Offline));
        assert!(t.record("a", Status::Offline).is_none());
        assert_eq!(t.record("a", Status::Online).unwrap().to, Status::Online);
    }

    #[test]
    fn overall_worst_wins() {
        let mut t = StatusTracker::default();
        let ids = vec!["a".to_string(), "b".to_string()];
        assert_eq!(t.overall(&[]), Status::Unknown);
        assert_eq!(t.overall(&ids), Status::Unknown);
        t.record("a", Status::Online);
        t.record("b", Status::Online);
        assert_eq!(t.overall(&ids), Status::Online);
        t.record("b", Status::Offline);
        assert_eq!(t.overall(&ids), Status::Offline);
        t.forget("b");
        assert_eq!(t.overall(&ids), Status::Unknown);
    }
}
