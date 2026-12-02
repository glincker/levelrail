use url::Url;

/// True only when `target` shares scheme, host and port with the profile origin.
pub fn is_same_origin(profile_origin: &str, target: &Url) -> bool {
    match Url::parse(profile_origin) {
        Ok(base) => base.origin() == target.origin() && base.origin().is_tuple(),
        Err(_) => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn u(s: &str) -> Url {
        Url::parse(s).unwrap()
    }

    #[test]
    fn pins_to_origin() {
        let o = "https://lr.example.com";
        assert!(is_same_origin(o, &u("https://lr.example.com/apps/1?x=2")));
        assert!(!is_same_origin(o, &u("http://lr.example.com/")));
        assert!(!is_same_origin(o, &u("https://lr.example.com:8443/")));
        assert!(!is_same_origin(o, &u("https://evil.example.com/")));
        assert!(!is_same_origin(o, &u("https://lr.example.com.evil.com/")));
        assert!(!is_same_origin(o, &u("file:///etc/hosts")));
        assert!(!is_same_origin(o, &u("javascript:alert(1)")));
        assert!(!is_same_origin("garbage", &u("https://lr.example.com/")));
    }
}
