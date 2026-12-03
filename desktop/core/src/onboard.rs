//! First registration on the local VM: when it has no user yet, the one time setup
//! code is fetched over the trusted VM shell and put in the login link fragment.

use crate::local::{self, Tools, VM_DATA};
use std::path::{Path, PathBuf};
use std::process::Command;
use std::time::Duration;
use url::Url;

const VM_HOST: &str = "levelrail.localhost";
const INSTANCE: &str = "levelrail";
/// sudo drops the unit's environment, so the guest data folder is named again.
const TOKEN_ARGS: [&str; 8] = ["shell", INSTANCE, "sudo", "env", "APP_DATA_DIR=/var/lib/levelrail/data", "/usr/local/bin/levelrail", "setup-token", "--plain"];

/// The setup code. No Debug, Display or Serialize, so it cannot be printed or sent to the page.
pub struct SetupToken(String);

impl SetupToken {
    /// Login link that pre-fills registration; a fragment never reaches the server.
    pub fn login_url(&self, origin: &str) -> Option<Url> {
        let mut u = Url::parse(origin).ok()?.join("/login").ok()?;
        u.set_fragment(Some(&format!("setup={}", self.0)));
        Some(u)
    }
}

/// Only the plain http loopback name the managed VM serves may receive the code.
pub fn is_vm_dashboard(origin: &str) -> bool {
    Url::parse(origin).is_ok_and(|u| u.scheme() == "http" && u.host_str() == Some(VM_HOST))
}

/// Any failure reads as "no", which keeps the plain login page.
pub fn needs_setup(origin: &str, timeout: Duration) -> bool {
    registration_open(origin, timeout).unwrap_or(false)
}

/// Asks the public setup status; None when the server did not give a usable answer.
pub fn registration_open(origin: &str, timeout: Duration) -> Option<bool> {
    let url = format!("{}/api/v1/auth/setup-status", origin.trim_end_matches('/'));
    let agent = ureq::AgentBuilder::new().timeout(timeout).redirects(0).build();
    agent
        .get(&url)
        .call()
        .ok()
        .filter(|r| r.status() == 200)
        .and_then(|r| r.into_json::<serde_json::Value>().ok())
        .and_then(|v| v.get("needs_setup")?.as_bool())
}

/// Accepts exactly one line of base64url, the shape the control plane generates.
pub fn parse_token(stdout: &str) -> Option<SetupToken> {
    let t = stdout.trim();
    let ok = (32..=128).contains(&t.len()) && t.bytes().all(|b| b.is_ascii_alphanumeric() || b == b'-' || b == b'_');
    ok.then(|| SetupToken(t.to_string()))
}

/// Mirrors the CLI's Lima home choice: the data folder, or a short one when sockets would not fit.
pub fn lima_home(home: &Path, socket_max: usize) -> PathBuf {
    let preferred = home.join(VM_DATA).join("lima");
    // ssh appends a dot and 16 random characters to its control socket path.
    if preferred.join(INSTANCE).join("ssh.sock").as_os_str().len() + 17 < socket_max {
        preferred
    } else {
        home.join(".lr-lima")
    }
}

/// Runs the fixed token command in the VM. Errors never carry command output.
pub fn fetch_vm_token(tools: &Tools, home: &Path, socket_max: usize, timeout: Duration) -> Result<SetupToken, &'static str> {
    let limactl = tools.limactl.as_ref().ok_or("limactl was not found")?;
    let mut c = Command::new(limactl);
    c.args(TOKEN_ARGS).env("PATH", &tools.path).env("LIMA_HOME", lima_home(home, socket_max)).stdin(std::process::Stdio::null());
    let o = local::run(c, timeout).map_err(|_| "the VM did not answer in time")?;
    if !o.ok {
        return Err("the VM could not print it");
    }
    parse_token(&o.stdout).ok_or("the VM sent something unexpected")
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::{Read, Write};

    const TOKEN: &str = "AbCdEfGhIjKlMnOpQrStUvWxYz0123456789-_abcde";

    #[test]
    fn token_shape_and_link() {
        let t = parse_token(&format!("{TOKEN}\n")).unwrap();
        assert_eq!(t.login_url("http://levelrail.localhost:8090").unwrap().as_str(), format!("http://levelrail.localhost:8090/login#setup={TOKEN}"));
        for bad in ["", "short", &format!("open: x\n{TOKEN}"), &format!("{TOKEN}&x=1"), &"a".repeat(200)] {
            assert!(parse_token(bad).is_none());
        }
    }

    #[test]
    fn only_the_vm_origin() {
        assert!(is_vm_dashboard("http://levelrail.localhost:8090"));
        assert!(!is_vm_dashboard("https://levelrail.localhost:8090"));
        assert!(!is_vm_dashboard("http://localhost:8090"));
        assert!(!is_vm_dashboard("https://lr.example.com"));
    }

    #[test]
    fn lima_home_falls_back_when_long() {
        assert_eq!(lima_home(Path::new("/Users/a"), 104), Path::new("/Users/a/Library/Application Support/Levelrail/vm/lima"));
        let long = format!("/Users/{}", "n".repeat(30));
        assert_eq!(lima_home(Path::new(&long), 104), Path::new(&long).join(".lr-lima"));
    }

    fn serve_once(status: &str, body: &'static str) -> String {
        let l = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = l.local_addr().unwrap();
        let reply = format!("HTTP/1.1 {status}\r\nContent-Type: application/json\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{body}", body.len());
        std::thread::spawn(move || {
            if let Ok((mut s, _)) = l.accept() {
                let _ = s.read(&mut [0u8; 1024]);
                let _ = s.write_all(reply.as_bytes());
            }
        });
        format!("http://{addr}")
    }

    #[test]
    fn setup_status() {
        let t = Duration::from_secs(3);
        assert!(needs_setup(&serve_once("200 OK", r#"{"needs_setup":true}"#), t));
        assert!(!needs_setup(&serve_once("200 OK", r#"{"needs_setup":false}"#), t));
        assert!(!needs_setup(&serve_once("404 Not Found", ""), t));
        assert_eq!(registration_open(&serve_once("404 Not Found", ""), t), None);
        assert_eq!(registration_open(&serve_once("200 OK", r#"{"needs_setup":false}"#), t), Some(false));
    }

    #[cfg(unix)]
    #[test]
    fn fetch_with_a_fake_limactl() {
        use std::os::unix::fs::PermissionsExt;
        let dir = tempfile::tempdir().unwrap();
        let fake = |body: String| {
            let p = dir.path().join("limactl");
            let want = TOKEN_ARGS.join(" ");
            std::fs::write(&p, format!("#!/bin/sh\n[ \"$*\" = '{want}' ] || exit 9\n[ -n \"$LIMA_HOME\" ] || exit 8\n{body}\n")).unwrap();
            std::fs::set_permissions(&p, std::fs::Permissions::from_mode(0o755)).unwrap();
            Tools { cli: None, limactl: Some(p), path: "/usr/bin:/bin".into() }
        };
        let run = |t: &Tools| fetch_vm_token(t, dir.path(), 104, Duration::from_secs(10));
        assert!(run(&fake(format!("echo {TOKEN}"))).is_ok());
        assert_eq!(run(&fake(format!("echo {TOKEN}; exit 1"))).err(), Some("the VM could not print it"));
        assert_eq!(run(&fake("echo an admin account already exists".into())).err(), Some("the VM sent something unexpected"));
    }
}
