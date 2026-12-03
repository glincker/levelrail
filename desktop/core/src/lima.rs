//! The Lima download the CLI offers when there is no limactl. The CLI fetches and verifies it.

use crate::local::Output;
use serde::{Deserialize, Serialize};
use std::path::PathBuf;

pub const STATUS_ARGS: [&str; 4] = ["vm", "lima", "status", "--json"];
pub const INSTALL_ARGS: [&str; 4] = ["vm", "lima", "install", "--yes"];

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct Offer {
    #[serde(rename(deserialize = "pinned_version"))]
    pub version: String,
    #[serde(rename(deserialize = "download_bytes"))]
    pub bytes: u64,
    /// Watched for progress; never sent to the page.
    #[serde(skip_serializing)]
    pub part_path: PathBuf,
}

#[derive(Deserialize)]
struct Installed {
    installed: bool,
}

/// None when a limactl exists, or the CLI is too old to download one.
pub fn parse_offer(o: &Output) -> Option<Offer> {
    let found: Installed = serde_json::from_str(&o.stdout).ok().filter(|_| o.ok)?;
    serde_json::from_str(&o.stdout).ok().filter(|_| !found.installed)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn offered_only_without_limactl() {
        let out = |ok, installed: bool| Output {
            ok,
            stdout: format!(r#"{{"installed":{installed},"pinned_version":"2.2.1","download_bytes":42,"part_path":"/d/x.part"}}"#),
            stderr: String::new(),
        };
        let offer = parse_offer(&out(true, false)).unwrap();
        assert_eq!((offer.version.as_str(), offer.bytes), ("2.2.1", 42));
        assert!(!serde_json::to_string(&offer).unwrap().contains("part"));
        assert_eq!(parse_offer(&out(true, true)), None);
        assert_eq!(parse_offer(&out(false, false)), None);
    }
}
