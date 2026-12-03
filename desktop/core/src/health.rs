use crate::status::Status;
use std::time::Duration;

/// Probes the server's public `/healthz` endpoint. Certificate errors count as offline;
/// there is no bypass.
pub fn check(origin: &str, timeout: Duration) -> Status {
    match probe(origin, timeout) {
        Ok(()) => Status::Online,
        Err(_) => Status::Offline,
    }
}

/// Like `check`, but says why the server did not answer.
pub fn probe(origin: &str, timeout: Duration) -> Result<(), String> {
    let url = format!("{}/healthz", origin.trim_end_matches('/'));
    let agent = ureq::AgentBuilder::new()
        .timeout(timeout)
        .redirects(0)
        .build();
    match agent.get(&url).call() {
        Ok(resp) if resp.status() == 200 => {
            let ok = resp
                .into_json::<serde_json::Value>()
                .ok()
                .and_then(|v| v.get("status").and_then(|s| s.as_str()).map(|s| s == "ok"))
                .unwrap_or(false);
            if ok {
                Ok(())
            } else {
                Err("the address answered but is not a healthy Levelrail".into())
            }
        }
        Ok(resp) => Err(format!("the server answered with HTTP {}", resp.status())),
        Err(ureq::Error::Status(code, _)) => Err(format!("the server answered with HTTP {code}")),
        Err(ureq::Error::Transport(t)) => Err(t.to_string()),
    }
}

/// `*.localhost` resolves to `::1` first. The VM holds that address with its own ssh forward;
/// anything else answering there would receive the page, its setup code and the password.
pub fn foreign_ipv6_listener(origin: &str) -> bool {
    let Ok(url) = url::Url::parse(origin) else { return false };
    let Some(port) = url.port_or_known_default() else { return false };
    let addr = std::net::SocketAddr::from((std::net::Ipv6Addr::LOCALHOST, port));
    match std::net::TcpStream::connect_timeout(&addr, Duration::from_secs(1)) {
        Err(e) if e.kind() != std::io::ErrorKind::TimedOut => false,
        _ => !listeners(port).is_some_and(|out| held_by_forward(&out, port)),
    }
}

/// lsof only lists this user's sockets without root, so another user's listener reads as foreign.
fn listeners(port: u16) -> Option<String> {
    let mut c = std::process::Command::new("/usr/sbin/lsof");
    c.args(["-nP", "-a", &format!("-iTCP:{port}"), "-sTCP:LISTEN", "-F", "pcn"]).stdin(std::process::Stdio::null());
    crate::local::run(c, Duration::from_secs(5)).ok().filter(|o| o.ok).map(|o| o.stdout)
}

/// Reads `lsof -F pcn`: exactly one process may listen on `[::1]:port`, it must be ssh, and the
/// same process must hold `127.0.0.1:port`, as Lima's one ssh master does. Mirrors the CLI.
pub fn held_by_forward(out: &str, port: u16) -> bool {
    let (v4, v6) = (format!("127.0.0.1:{port}"), format!("[::1]:{port}"));
    // (command, holds v4, holds v6) per process block.
    let mut procs: Vec<(&str, bool, bool)> = Vec::new();
    for line in out.lines() {
        let Some(tag) = line.chars().next() else { continue };
        let value = &line[tag.len_utf8()..];
        if tag == 'p' {
            procs.push(("", false, false));
            continue;
        }
        let Some(p) = procs.last_mut() else { continue };
        match tag {
            'c' => p.0 = value,
            'n' => {
                p.1 |= value == v4;
                p.2 |= value == v6;
            }
            _ => {}
        }
    }
    let mut holders = procs.iter().filter(|p| p.2);
    matches!((holders.next(), holders.next()), (Some(&("ssh", true, true)), None))
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::{Read, Write};
    use std::net::TcpListener;

    fn serve_once(response: &'static str) -> String {
        let l = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = l.local_addr().unwrap();
        std::thread::spawn(move || {
            if let Ok((mut s, _)) = l.accept() {
                let mut buf = [0u8; 1024];
                let _ = s.read(&mut buf);
                let _ = s.write_all(response.as_bytes());
            }
        });
        format!("http://{addr}")
    }

    const T: Duration = Duration::from_secs(3);

    #[test]
    fn ok_is_online() {
        let o = serve_once("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 15\r\nConnection: close\r\n\r\n{\"status\":\"ok\"}");
        assert_eq!(check(&o, T), Status::Online);
    }

    #[test]
    fn wrong_body_and_errors_are_offline() {
        let o = serve_once("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nhi");
        assert_eq!(check(&o, T), Status::Offline);
        let o = serve_once("HTTP/1.1 503 Service Unavailable\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
        assert_eq!(check(&o, T), Status::Offline);
        let o = serve_once("HTTP/1.1 302 Found\r\nLocation: http://x\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
        assert_eq!(check(&o, T), Status::Offline);
    }

    #[test]
    fn detects_a_listener_on_ipv6_loopback() {
        let Ok(l) = TcpListener::bind("[::1]:0") else { return };
        let origin = format!("http://levelrail.localhost:{}", l.local_addr().unwrap().port());
        assert!(foreign_ipv6_listener(&origin));
        drop(l);
        assert!(!foreign_ipv6_listener(&origin));
    }

    #[test]
    fn only_the_vm_forward_is_trusted_on_ipv6() {
        let ours = "p10\ncssh\nf7\nn127.0.0.1:9000\nf8\nn[::1]:9000\n";
        assert!(held_by_forward(ours, 9000));
        assert!(held_by_forward(&format!("{ours}p11\ncnode\nn*:9000\n"), 9000));
        for bad in [
            "p10\ncssh\nn127.0.0.1:9000\np11\ncnode\nn[::1]:9000\n",
            "p10\ncssh\nn127.0.0.1:9000\np11\ncssh\nn[::1]:9000\n",
            "p11\ncnode\nn127.0.0.1:9000\nn[::1]:9000\n",
            "p10\ncssh\nn127.0.0.1:9000\n",
            "",
        ] {
            assert!(!held_by_forward(bad, 9000), "{bad}");
        }
        assert!(!held_by_forward(&format!("{ours}p11\ncnode\nn[::1]:9000\n"), 9000));
    }

    #[test]
    fn closed_port_is_offline() {
        let l = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = l.local_addr().unwrap();
        drop(l);
        assert_eq!(check(&format!("http://{addr}"), T), Status::Offline);
    }
}
