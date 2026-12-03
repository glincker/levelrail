//! Tray menu as plain data, so the shell only renders it and tests need no GUI.

use crate::profile::Profile;
use crate::status::{Status, StatusTracker};

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Entry {
    Header(String),
    Item { id: String, label: String, enabled: bool },
    Check { id: String, label: String, checked: bool },
    Submenu { label: String, children: Vec<Entry> },
    Separator,
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Action {
    OpenActive,
    Select(String),
    ShowProfiles,
    Refresh,
    InstallUpdate,
    Quit,
    Unknown,
}

pub const ID_OPEN: &str = "open_active";
pub const ID_SHOW: &str = "show";
pub const ID_REFRESH: &str = "refresh";
pub const ID_UPDATE: &str = "update";
pub const ID_QUIT: &str = "quit";
const SELECT_PREFIX: &str = "select:";

pub fn parse_action(id: &str) -> Action {
    if let Some(pid) = id.strip_prefix(SELECT_PREFIX) {
        return Action::Select(pid.to_string());
    }
    match id {
        ID_OPEN => Action::OpenActive,
        ID_SHOW => Action::ShowProfiles,
        ID_REFRESH => Action::Refresh,
        ID_UPDATE => Action::InstallUpdate,
        ID_QUIT => Action::Quit,
        _ => Action::Unknown,
    }
}

/// The chosen profile if it still exists, else the first one, else none.
pub fn resolve_active<'a>(profiles: &'a [Profile], chosen: Option<&str>) -> Option<&'a Profile> {
    chosen
        .and_then(|id| profiles.iter().find(|p| p.id == id))
        .or_else(|| profiles.first())
}

/// Builds the menu and the overall status for the icon. `update` is a pending version, if any.
pub fn build(
    profiles: &[Profile],
    tracker: &StatusTracker,
    chosen: Option<&str>,
    update: Option<&str>,
) -> (Vec<Entry>, Status) {
    let ids: Vec<String> = profiles.iter().map(|p| p.id.clone()).collect();
    let overall = tracker.overall(&ids);
    let active = resolve_active(profiles, chosen);

    let mut out = vec![Entry::Header(format!("Levelrail: {}", overall.label())), Entry::Separator];
    out.push(Entry::Item {
        id: ID_OPEN.into(),
        label: match active {
            Some(p) => format!("Open {}", p.name),
            None => "Open dashboard".into(),
        },
        enabled: active.is_some(),
    });
    if let Some(a) = active {
        let children = profiles
            .iter()
            .map(|p| Entry::Check {
                id: format!("{SELECT_PREFIX}{}", p.id),
                label: format!("{} ({})", p.name, tracker.get(&p.id).label()),
                checked: p.id == a.id,
            })
            .collect();
        out.push(Entry::Submenu { label: "Server".into(), children });
    }
    out.push(Entry::Separator);
    out.push(Entry::Item { id: ID_SHOW.into(), label: "Profiles...".into(), enabled: true });
    out.push(Entry::Item { id: ID_REFRESH.into(), label: "Refresh now".into(), enabled: true });
    if let Some(v) = update {
        out.push(Entry::Item { id: ID_UPDATE.into(), label: format!("Install update {v}"), enabled: true });
    }
    out.push(Entry::Separator);
    out.push(Entry::Item { id: ID_QUIT.into(), label: "Quit".into(), enabled: true });
    (out, overall)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn prof(id: &str, name: &str) -> Profile {
        Profile { id: id.into(), name: name.into(), origin: format!("https://{id}.example.com") }
    }

    #[test]
    fn parses_actions() {
        assert_eq!(parse_action("select:abc"), Action::Select("abc".into()));
        assert_eq!(parse_action("open_active"), Action::OpenActive);
        assert_eq!(parse_action("quit"), Action::Quit);
        assert_eq!(parse_action("nope"), Action::Unknown);
    }

    #[test]
    fn empty_profiles_disable_open_and_hide_picker() {
        let (m, s) = build(&[], &StatusTracker::default(), None, None);
        assert_eq!(s, Status::Unknown);
        assert!(m.iter().any(|e| matches!(e, Entry::Item { id, enabled: false, .. } if id == ID_OPEN)));
        assert!(!m.iter().any(|e| matches!(e, Entry::Submenu { .. })));
    }

    #[test]
    fn picker_checks_chosen_and_falls_back_to_first() {
        let ps = [prof("a", "Alpha"), prof("b", "Beta")];
        let t = StatusTracker::default();
        for (chosen, want) in [(Some("b"), "select:b"), (Some("gone"), "select:a"), (None, "select:a")] {
            let (m, _) = build(&ps, &t, chosen, None);
            let kids = m
                .iter()
                .find_map(|e| match e {
                    Entry::Submenu { children, .. } => Some(children.clone()),
                    _ => None,
                })
                .unwrap();
            let checked: Vec<_> = kids
                .iter()
                .filter_map(|e| match e {
                    Entry::Check { id, checked: true, .. } => Some(id.as_str()),
                    _ => None,
                })
                .collect();
            assert_eq!(checked, vec![want]);
        }
    }

    #[test]
    fn update_item_only_when_pending() {
        let has = |m: &[Entry]| m.iter().any(|e| matches!(e, Entry::Item { id, .. } if id == ID_UPDATE));
        let t = StatusTracker::default();
        assert!(!has(&build(&[], &t, None, None).0));
        assert!(has(&build(&[], &t, None, Some("1.2.3")).0));
    }
}
