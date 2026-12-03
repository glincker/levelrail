use std::time::Duration;

const TIMEOUT_ENV: &str = "APP_DESKTOP_HTTP_TIMEOUT_SECONDS";
const DEFAULT_TIMEOUT_SECONDS: u64 = 10;

/// Reads the HTTP timeout from the environment; bad or zero values fall back to the default.
pub fn http_timeout() -> Duration {
    timeout_from(std::env::var(TIMEOUT_ENV).ok().as_deref())
}

pub fn timeout_from(raw: Option<&str>) -> Duration {
    secs_from(raw, DEFAULT_TIMEOUT_SECONDS)
}

/// Seconds between background status checks, from `APP_DESKTOP_POLL_SECONDS`.
pub fn poll_interval() -> Duration {
    secs_from(std::env::var("APP_DESKTOP_POLL_SECONDS").ok().as_deref(), 30)
}

/// Upper bound for starting or stopping a local runtime, from `APP_DESKTOP_CLI_TIMEOUT_SECONDS`.
pub fn cli_timeout() -> Duration {
    secs_from(std::env::var("APP_DESKTOP_CLI_TIMEOUT_SECONDS").ok().as_deref(), 300)
}

/// Upper bound for downloading, creating and booting the VM, from `APP_DESKTOP_SETUP_TIMEOUT_SECONDS`.
/// Longer than the CLI's own first boot maximum, so the CLI is the one that gives up.
pub fn setup_timeout() -> Duration {
    secs_from(std::env::var("APP_DESKTOP_SETUP_TIMEOUT_SECONDS").ok().as_deref(), 3600)
}

/// How long a timed out command gets to clean up before it is killed, from `APP_DESKTOP_STOP_GRACE_SECONDS`.
pub fn stop_grace() -> Duration {
    secs_from(std::env::var("APP_DESKTOP_STOP_GRACE_SECONDS").ok().as_deref(), 150)
}

/// Bound for each first run probe, from `APP_DESKTOP_DETECT_TIMEOUT_SECONDS`.
pub fn detect_timeout() -> Duration {
    secs_from(std::env::var("APP_DESKTOP_DETECT_TIMEOUT_SECONDS").ok().as_deref(), 5)
}

/// Free disk below this warns before VM setup, from `APP_DESKTOP_MIN_FREE_GIB`.
pub fn min_free_gib() -> u64 {
    positive_from(std::env::var("APP_DESKTOP_MIN_FREE_GIB").ok().as_deref(), 10)
}

/// Longest unix socket path Lima may bind, shared with the CLI through `APP_VM_SOCKET_PATH_MAX`.
pub fn socket_path_max() -> usize {
    positive_from(std::env::var("APP_VM_SOCKET_PATH_MAX").ok().as_deref(), 104) as usize
}

fn positive_from(raw: Option<&str>, default: u64) -> u64 {
    raw.and_then(|v| v.trim().parse::<u64>().ok()).filter(|v| *v > 0).unwrap_or(default)
}

pub fn secs_from(raw: Option<&str>, default: u64) -> Duration {
    Duration::from_secs(positive_from(raw, default))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn default_and_override() {
        assert_eq!(timeout_from(None), Duration::from_secs(10));
        assert_eq!(timeout_from(Some("3")), Duration::from_secs(3));
        assert_eq!(timeout_from(Some("0")), Duration::from_secs(10));
        assert_eq!(timeout_from(Some("abc")), Duration::from_secs(10));
    }
}
