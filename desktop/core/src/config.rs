use std::time::Duration;

const TIMEOUT_ENV: &str = "APP_DESKTOP_HTTP_TIMEOUT_SECONDS";
const DEFAULT_TIMEOUT_SECONDS: u64 = 10;

/// Reads the HTTP timeout from the environment; bad or zero values fall back to the default.
pub fn http_timeout() -> Duration {
    timeout_from(std::env::var(TIMEOUT_ENV).ok().as_deref())
}

pub fn timeout_from(raw: Option<&str>) -> Duration {
    let secs = raw
        .and_then(|v| v.trim().parse::<u64>().ok())
        .filter(|v| *v > 0)
        .unwrap_or(DEFAULT_TIMEOUT_SECONDS);
    Duration::from_secs(secs)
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
