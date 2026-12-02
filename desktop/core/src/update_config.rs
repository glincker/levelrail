//! Updater settings read from the environment. Disabled until both an HTTPS feed
//! endpoint and a public key are set, so an unconfigured build never phones home.

use std::time::Duration;
use url::Url;

const ENDPOINT_ENV: &str = "APP_DESKTOP_UPDATE_ENDPOINT";
const PUBKEY_ENV: &str = "APP_DESKTOP_UPDATE_PUBKEY";
const HOURS_ENV: &str = "APP_DESKTOP_UPDATE_CHECK_HOURS";
const DEFAULT_HOURS: u64 = 24;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct UpdateConfig {
    pub endpoint: Url,
    pub pubkey: String,
    pub interval: Duration,
}

pub fn from_env() -> Option<UpdateConfig> {
    from_values(
        std::env::var(ENDPOINT_ENV).ok().as_deref(),
        std::env::var(PUBKEY_ENV).ok().as_deref(),
        std::env::var(HOURS_ENV).ok().as_deref(),
    )
}

pub fn from_values(endpoint: Option<&str>, pubkey: Option<&str>, hours: Option<&str>) -> Option<UpdateConfig> {
    let endpoint = Url::parse(endpoint?.trim()).ok().filter(|u| u.scheme() == "https")?;
    let pubkey = pubkey?.trim();
    if pubkey.is_empty() {
        return None;
    }
    let hours = hours
        .and_then(|v| v.trim().parse::<u64>().ok())
        .filter(|v| *v > 0)
        .unwrap_or(DEFAULT_HOURS);
    Some(UpdateConfig { endpoint, pubkey: pubkey.to_string(), interval: Duration::from_secs(hours * 3600) })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn disabled_without_both_values() {
        assert!(from_values(None, None, None).is_none());
        assert!(from_values(Some("https://u.example.com/f.json"), None, None).is_none());
        assert!(from_values(Some("https://u.example.com/f.json"), Some("  "), None).is_none());
        assert!(from_values(None, Some("key"), None).is_none());
    }

    #[test]
    fn rejects_plain_http_and_garbage() {
        assert!(from_values(Some("http://u.example.com/f.json"), Some("key"), None).is_none());
        assert!(from_values(Some("not a url"), Some("key"), None).is_none());
    }

    #[test]
    fn interval_defaults_and_overrides() {
        let c = from_values(Some("https://u.example.com/f.json"), Some("key"), None).unwrap();
        assert_eq!(c.interval, Duration::from_secs(24 * 3600));
        let c = from_values(Some("https://u.example.com/f.json"), Some("key"), Some("6")).unwrap();
        assert_eq!(c.interval, Duration::from_secs(6 * 3600));
        let c = from_values(Some("https://u.example.com/f.json"), Some("key"), Some("0")).unwrap();
        assert_eq!(c.interval, Duration::from_secs(24 * 3600));
    }
}
