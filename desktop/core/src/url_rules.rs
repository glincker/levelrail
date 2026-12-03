use thiserror::Error;
use url::{Host, Url};

#[derive(Debug, Error, PartialEq, Eq)]
pub enum UrlError {
    #[error("enter a valid URL")]
    Invalid,
    #[error("https is required (http is only allowed for localhost and 127.0.0.1)")]
    InsecureScheme,
    #[error("the URL must not contain a username or password")]
    HasCredentials,
}

/// Validates a control plane URL and returns its origin, without path, query or fragment.
pub fn normalize_profile_url(input: &str) -> Result<String, UrlError> {
    let url = Url::parse(input.trim()).map_err(|_| UrlError::Invalid)?;
    if !url.username().is_empty() || url.password().is_some() {
        return Err(UrlError::HasCredentials);
    }
    let host = url.host().ok_or(UrlError::Invalid)?;
    match url.scheme() {
        "https" => {}
        "http" if is_loopback_name(&host) => {}
        "http" => return Err(UrlError::InsecureScheme),
        _ => return Err(UrlError::Invalid),
    }
    Ok(url.origin().ascii_serialization())
}

/// Host name the managed VM serves its dashboard on; it resolves to loopback.
const VM_DASHBOARD_HOST: &str = "levelrail.localhost";

// Only the names the product documents; other loopback forms stay https only.
fn is_loopback_name(host: &Host<&str>) -> bool {
    match host {
        Host::Domain(d) => d.eq_ignore_ascii_case("localhost") || d.eq_ignore_ascii_case(VM_DASHBOARD_HOST),
        Host::Ipv4(ip) => ip.octets() == [127, 0, 0, 1],
        Host::Ipv6(_) => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn accepts_https_and_normalizes() {
        assert_eq!(
            normalize_profile_url(" https://Example.com/dash?x=1#f ").unwrap(),
            "https://example.com"
        );
        assert_eq!(normalize_profile_url("https://a.io:8443/").unwrap(), "https://a.io:8443");
    }

    #[test]
    fn http_only_for_localhost() {
        assert_eq!(normalize_profile_url("http://localhost:8080").unwrap(), "http://localhost:8080");
        assert_eq!(normalize_profile_url("http://127.0.0.1:9").unwrap(), "http://127.0.0.1:9");
        assert_eq!(normalize_profile_url("http://levelrail.localhost:8090/").unwrap(), "http://levelrail.localhost:8090");
        assert_eq!(normalize_profile_url("http://evil.localhost"), Err(UrlError::InsecureScheme));
        assert_eq!(normalize_profile_url("http://example.com"), Err(UrlError::InsecureScheme));
        assert_eq!(normalize_profile_url("http://127.0.0.2"), Err(UrlError::InsecureScheme));
        assert_eq!(normalize_profile_url("http://[::1]:80"), Err(UrlError::InsecureScheme));
    }

    #[test]
    fn rejects_bad_input() {
        assert_eq!(normalize_profile_url("not a url"), Err(UrlError::Invalid));
        assert_eq!(normalize_profile_url("ftp://example.com"), Err(UrlError::Invalid));
        assert_eq!(normalize_profile_url("file:///etc/passwd"), Err(UrlError::Invalid));
        assert_eq!(normalize_profile_url("https://u:p@example.com"), Err(UrlError::HasCredentials));
        assert_eq!(normalize_profile_url(""), Err(UrlError::Invalid));
    }
}
