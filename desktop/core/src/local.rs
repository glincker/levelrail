//! Drives the local runtimes through the Levelrail CLI. The app never reimplements them.

use crate::url_rules::normalize_profile_url;
use serde::{Deserialize, Serialize};
use std::ffi::OsString;
use std::io::Read;
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::time::{Duration, Instant};

pub const CLI_NAME: &str = "levelrail-cli";
const CLI_ENV: &str = "APP_DESKTOP_CLI";
/// The CLI's data folder for the managed VM, below the home folder.
pub const VM_DATA: &str = "Library/Application Support/Levelrail/vm";

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(tag = "state", rename_all = "snake_case")]
pub enum Runtime {
    /// A prerequisite is missing; `detail` says which.
    Unavailable { detail: String },
    NotSetUp,
    Stopped,
    Running { url: String },
    /// A lifecycle command is working on it, here or elsewhere. Nothing may interrupt it.
    Busy { operation: String, since: String },
    Error { detail: String },
}

/// GUI apps start with a minimal PATH, so the usual install folders are added.
pub fn search_dirs(home: Option<&Path>, path: Option<OsString>) -> Vec<PathBuf> {
    let mut dirs: Vec<PathBuf> = path.map(|p| std::env::split_paths(&p).collect()).unwrap_or_default();
    if let Some(h) = home {
        dirs.push(h.join(".local/bin"));
    }
    dirs.extend(["/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"].map(PathBuf::from));
    let mut seen = std::collections::HashSet::new();
    dirs.retain(|d| seen.insert(d.clone()));
    dirs
}

pub fn find_tool(name: &str, dirs: &[PathBuf]) -> Option<PathBuf> {
    dirs.iter().map(|d| d.join(name)).find(|p| p.is_file())
}

pub struct Tools {
    pub cli: Option<PathBuf>,
    pub limactl: Option<PathBuf>,
    pub path: OsString,
}

pub fn discover() -> Tools {
    let home = std::env::var_os("HOME").map(PathBuf::from);
    let dirs = search_dirs(home.as_deref(), std::env::var_os("PATH"));
    let exe = std::env::current_exe().ok();
    Tools {
        cli: find_cli(std::env::var_os(CLI_ENV), exe.as_deref().and_then(Path::parent), &dirs),
        limactl: home.as_deref().and_then(managed_limactl).or_else(|| find_tool("limactl", &dirs)),
        path: std::env::join_paths(&dirs).unwrap_or_default(),
    }
}

/// The override wins, then the copy shipped inside the app, then the usual folders.
pub fn find_cli(explicit: Option<OsString>, app_dir: Option<&Path>, dirs: &[PathBuf]) -> Option<PathBuf> {
    if let Some(p) = explicit {
        return Some(PathBuf::from(p)).filter(|p| p.is_file());
    }
    let name = format!("{CLI_NAME}{}", std::env::consts::EXE_SUFFIX);
    app_dir.map(|d| d.join(name)).filter(|p| p.is_file()).or_else(|| find_tool(CLI_NAME, dirs))
}

/// A limactl in the CLI's data folder: placed by hand, else the newest pinned download.
pub fn managed_limactl(home: &Path) -> Option<PathBuf> {
    let data = home.join(VM_DATA);
    let manual = data.join("bin/limactl");
    if manual.is_file() {
        return Some(manual);
    }
    let version = |name: &str| name.split('.').map(|p| p.parse::<u64>().ok()).collect::<Option<Vec<_>>>().filter(|v| v.len() == 3);
    std::fs::read_dir(data.join("limactl-dist"))
        .ok()?
        .filter_map(Result::ok)
        .filter_map(|e| Some((version(e.file_name().to_str()?)?, e.path().join("bin/limactl"))))
        .filter(|(_, p)| p.is_file())
        .max_by(|a, b| a.0.cmp(&b.0))
        .map(|(_, p)| p)
}

impl Tools {
    pub fn command(&self, program: &Path) -> Command {
        let mut c = Command::new(program);
        c.env("PATH", &self.path).env("APP_VM_EXPERIMENTAL", "on").stdin(Stdio::null());
        c
    }
}

pub struct Output {
    pub ok: bool,
    pub stdout: String,
    pub stderr: String,
}

/// Asks first, so the CLI can still stop a VM it was booting, then kills.
fn end(child: &mut std::process::Child, grace: Duration) {
    #[cfg(unix)]
    {
        let asked = Command::new("/bin/kill").args(["-TERM", &child.id().to_string()]).status();
        let deadline = Instant::now() + grace;
        while asked.as_ref().is_ok_and(|s| s.success()) && Instant::now() < deadline {
            if !matches!(child.try_wait(), Ok(None)) {
                return;
            }
            std::thread::sleep(Duration::from_millis(100));
        }
    }
    #[cfg(not(unix))]
    let _ = grace;
    let _ = child.kill();
    let _ = child.wait();
}

/// Runs a command and ends it when the deadline passes, so a hung tool cannot freeze the app.
pub fn run(mut cmd: Command, timeout: Duration) -> Result<Output, String> {
    let mut child = cmd
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
        .map_err(|e| format!("could not start: {e}"))?;
    let drain = |r: Option<Box<dyn Read + Send>>| {
        let (tx, rx) = std::sync::mpsc::channel();
        std::thread::spawn(move || {
            let mut s = String::new();
            if let Some(mut r) = r {
                let _ = r.read_to_string(&mut s);
            }
            let _ = tx.send(s);
        });
        rx
    };
    let out = drain(child.stdout.take().map(|r| Box::new(r) as Box<dyn Read + Send>));
    let err = drain(child.stderr.take().map(|r| Box::new(r) as Box<dyn Read + Send>));
    let deadline = Instant::now() + timeout;
    let status = loop {
        if let Some(s) = child.try_wait().map_err(|e| e.to_string())? {
            break s;
        }
        if Instant::now() >= deadline {
            end(&mut child, crate::config::stop_grace());
            return Err(format!("timed out after {} seconds", timeout.as_secs()));
        }
        std::thread::sleep(Duration::from_millis(100));
    };
    // A grandchild can keep the pipe open after exit, so reading is bounded too.
    let grace = Duration::from_secs(2);
    Ok(Output {
        ok: status.success(),
        stdout: out.recv_timeout(grace).unwrap_or_default(),
        stderr: err.recv_timeout(grace).unwrap_or_default(),
    })
}

/// Last non empty line, which is where the CLI puts its reason.
pub fn reason(stderr: &str) -> String {
    stderr
        .lines()
        .rev()
        .map(str::trim)
        .find(|l| !l.is_empty())
        .unwrap_or("the command failed without a message")
        .to_string()
}

fn running(url: &str) -> Runtime {
    match normalize_profile_url(url) {
        Ok(url) => Runtime::Running { url },
        Err(e) => Runtime::Error { detail: format!("unexpected dashboard address: {e}") },
    }
}

#[derive(Deserialize)]
struct DevStatus {
    running: bool,
    #[serde(default)]
    dashboard_url: String,
}

pub fn parse_dev_status(o: &Output) -> Runtime {
    if !o.ok {
        return Runtime::Error { detail: reason(&o.stderr) };
    }
    match serde_json::from_str::<DevStatus>(&o.stdout) {
        Ok(s) if s.running => running(&s.dashboard_url),
        Ok(_) => Runtime::Stopped,
        Err(_) => Runtime::Error { detail: "unreadable status from the CLI; update it".into() },
    }
}

#[derive(Deserialize)]
struct VmStatus {
    state: String,
    #[serde(default)]
    dashboard_url: String,
    #[serde(default)]
    dashboard_blocked: String,
    #[serde(default)]
    operation: String,
    #[serde(default)]
    operation_since: String,
    #[serde(default)]
    starting_until: String,
}

pub fn parse_vm_status(o: &Output) -> Runtime {
    if !o.ok {
        if o.stderr.contains("not initialised") {
            return Runtime::NotSetUp;
        }
        return Runtime::Error { detail: reason(&o.stderr) };
    }
    match serde_json::from_str::<VmStatus>(&o.stdout) {
        // The CLI only sends these while work is in progress, so they outrank the state.
        Ok(s) if !s.operation.is_empty() || !s.starting_until.is_empty() => {
            let operation = if s.operation.is_empty() { "start".into() } else { s.operation };
            Runtime::Busy { operation, since: s.operation_since }
        }
        Ok(s) => match s.state.as_str() {
            "running" if !s.dashboard_blocked.is_empty() => Runtime::Error { detail: s.dashboard_blocked },
            "running" => running(&s.dashboard_url),
            "not created" => Runtime::NotSetUp,
            _ => Runtime::Stopped,
        },
        Err(_) => Runtime::Error { detail: "unreadable status from the CLI; update it".into() },
    }
}

/// An unfinished VM setup as `vm status --json` reports it.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct VmSetup {
    /// Resuming has not helped, so only creating it again is likely to.
    pub recreate_advised: bool,
}

/// None when setup is complete, work is in progress or the status is unreadable.
pub fn parse_vm_setup(o: &Output) -> Option<VmSetup> {
    let v: serde_json::Value = serde_json::from_str(&o.stdout).ok().filter(|_| o.ok)?;
    let flag = |k: &str| v.get(k).and_then(serde_json::Value::as_bool).unwrap_or(false);
    flag("setup_incomplete").then(|| VmSetup { recreate_advised: flag("recreate_advised") })
}

/// Opt-in host Docker access as `vm status --json` reports it.
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct DockerAccess {
    pub enabled: bool,
    pub active: bool,
    pub host_path: String,
    pub recheck_seconds: u64,
    pub recheck_stale: bool,
    pub last_recheck: Option<LastRecheck>,
}

#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[serde(default)]
pub struct LastRecheck {
    pub at: String,
    pub result: String,
    pub detail: String,
}

/// None for a CLI without the feature or an unreadable status.
pub fn parse_vm_docker(o: &Output) -> Option<DockerAccess> {
    let v: serde_json::Value = serde_json::from_str(&o.stdout).ok().filter(|_| o.ok)?;
    serde_json::from_value(v.get("docker_socket")?.clone()).ok()
}

/// Used until a status names the interval.
pub const DEFAULT_RECHECK: Duration = Duration::from_secs(300);

pub fn recheck_interval(access: Option<&DockerAccess>) -> Duration {
    access.map(|d| d.recheck_seconds).filter(|s| *s > 0).map(Duration::from_secs).unwrap_or(DEFAULT_RECHECK)
}

pub fn recheck_due(since_last: Option<Duration>, interval: Duration) -> bool {
    since_last.is_none_or(|d| d >= interval)
}

/// Release tag from `levelrail-cli version`, used to fetch the matching control plane.
pub fn parse_cli_version(stdout: &str) -> Option<String> {
    let v = stdout.lines().find_map(|l| l.trim().strip_prefix("cli version:"))?.trim();
    let digits = v.strip_prefix('v')?;
    let ok = digits.split('.').count() == 3 && digits.split('.').all(|p| !p.is_empty() && p.bytes().all(|b| b.is_ascii_digit()));
    ok.then(|| v.to_string())
}

/// Expected sha256 of `asset` from a `checksums.txt` body.
pub fn checksum_for(checksums: &str, asset: &str) -> Option<String> {
    checksums.lines().find_map(|l| {
        let mut it = l.split_whitespace();
        let (sum, name) = (it.next()?, it.next()?);
        let hex = sum.len() == 64 && sum.bytes().all(|b| b.is_ascii_hexdigit());
        (hex && name.trim_start_matches('*') == asset).then(|| sum.to_ascii_lowercase())
    })
}

/// Size from `curl -I -L` output; the last header block is the one after redirects.
pub fn content_length(headers: &str) -> Option<u64> {
    headers
        .lines()
        .filter_map(|l| l.split_once(':'))
        .filter(|(k, _)| k.trim().eq_ignore_ascii_case("content-length"))
        .filter_map(|(_, v)| v.trim().parse::<u64>().ok())
        .next_back()
        .filter(|n| *n > 0)
}

/// What the VM is doing, from the newest non debug line of Lima's host agent log.
pub fn boot_activity(log: &str) -> Option<String> {
    log.lines().rev().find_map(|l| {
        let v: serde_json::Value = serde_json::from_str(l).ok()?;
        if v.get("level")?.as_str()? == "debug" {
            return None;
        }
        let msg = v.get("msg")?.as_str()?;
        Some(msg.chars().take(160).collect())
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn out(ok: bool, stdout: &str, stderr: &str) -> Output {
        Output { ok, stdout: stdout.into(), stderr: stderr.into() }
    }

    #[test]
    fn dev_states() {
        assert_eq!(parse_dev_status(&out(true, r#"{"running":false,"data_dir":"/x"}"#, "")), Runtime::Stopped);
        assert_eq!(
            parse_dev_status(&out(true, r#"{"running":true,"dashboard_url":"http://127.0.0.1:8080"}"#, "")),
            Runtime::Running { url: "http://127.0.0.1:8080".into() }
        );
        assert!(matches!(
            parse_dev_status(&out(true, r#"{"running":true,"dashboard_url":"http://evil.example.com"}"#, "")),
            Runtime::Error { .. }
        ));
        assert!(matches!(parse_dev_status(&out(true, "nope", "")), Runtime::Error { .. }));
    }

    #[test]
    fn vm_states() {
        assert_eq!(parse_vm_status(&out(false, "", "x vm status: not initialised; run init\n")), Runtime::NotSetUp);
        assert_eq!(parse_vm_status(&out(true, r#"{"state":"stopped"}"#, "")), Runtime::Stopped);
        assert_eq!(
            parse_vm_status(&out(true, r#"{"state":"running","dashboard_url":"http://levelrail.localhost:8090/"}"#, "")),
            Runtime::Running { url: "http://levelrail.localhost:8090".into() }
        );
        assert_eq!(parse_vm_status(&out(false, "", "a\nboom\n\n")), Runtime::Error { detail: "boom".into() });
        assert_eq!(
            parse_vm_status(&out(true, r#"{"state":"running","dashboard_url":"","dashboard_blocked":"port taken"}"#, "")),
            Runtime::Error { detail: "port taken".into() }
        );
    }

    #[test]
    fn work_in_progress_is_never_a_problem_or_stopped() {
        let busy = |operation: &str, since: &str| Runtime::Busy { operation: operation.into(), since: since.into() };
        let o = out(true, r#"{"state":"not created","operation":"init","operation_since":"2026-12-02T10:00:00Z"}"#, "");
        assert_eq!(parse_vm_status(&o), busy("init", "2026-12-02T10:00:00Z"));
        let o = out(true, r#"{"state":"running","dashboard_url":"","dashboard_blocked":"held","starting_until":"2026-12-02T10:03:00Z"}"#, "");
        assert_eq!(parse_vm_status(&o), busy("start", ""));
        let o = out(true, r#"{"state":"stopped","operation":"start"}"#, "");
        assert_eq!(parse_vm_status(&o), busy("start", ""));
    }

    #[test]
    fn unfinished_setup() {
        assert_eq!(parse_vm_setup(&out(true, r#"{"state":"stopped"}"#, "")), None);
        assert_eq!(parse_vm_setup(&out(true, r#"{"state":"stopped","setup_incomplete":true}"#, "")), Some(VmSetup { recreate_advised: false }));
        assert_eq!(parse_vm_setup(&out(true, r#"{"setup_incomplete":true,"recreate_advised":true}"#, "")), Some(VmSetup { recreate_advised: true }));
    }

    #[test]
    fn docker_access_and_schedule() {
        let o = out(true, r#"{"state":"running","docker_socket":{"enabled":true,"active":true,"host_path":"/x/docker.sock","recheck_seconds":120,"last_recheck":{"at":"t","result":"pass"}}}"#, "");
        let d = parse_vm_docker(&o).unwrap();
        assert!(d.enabled && d.active && d.last_recheck.as_ref().unwrap().result == "pass");
        assert_eq!(recheck_interval(Some(&d)), Duration::from_secs(120));
        assert_eq!(recheck_interval(None), DEFAULT_RECHECK);
        assert_eq!(parse_vm_docker(&out(true, r#"{"state":"stopped"}"#, "")), None);
        assert_eq!(parse_vm_docker(&out(false, "", "boom")), None);
        assert!(recheck_due(None, DEFAULT_RECHECK));
        assert!(!recheck_due(Some(Duration::from_secs(1)), DEFAULT_RECHECK));
        assert!(recheck_due(Some(DEFAULT_RECHECK), DEFAULT_RECHECK));
    }

    #[test]
    fn version_and_checksum() {
        assert_eq!(parse_cli_version("cli version:      v1.5.18\ncommit: x\n"), Some("v1.5.18".into()));
        assert_eq!(parse_cli_version("cli version: dev\n"), None);
        assert_eq!(parse_cli_version("cli version: v1.5.18/../x\n"), None);
        let sum = "a".repeat(64);
        let body = format!("{sum}  levelrail-linux-arm64\n{}  other\n", "b".repeat(64));
        assert_eq!(checksum_for(&body, "levelrail-linux-arm64"), Some(sum));
        assert_eq!(checksum_for(&body, "missing"), None);
    }

    #[test]
    fn size_after_redirects() {
        let h = "HTTP/2 302\r\ncontent-length: 0\r\n\r\nHTTP/2 200\r\nContent-Length: 42\r\n";
        assert_eq!(content_length(h), Some(42));
        assert_eq!(content_length("HTTP/2 200\r\n"), None);
    }

    #[test]
    fn newest_boot_line() {
        let log = "{\"level\":\"info\",\"msg\":\"Booting\"}\n{\"level\":\"debug\",\"msg\":\"noise\"}\nnot json\n";
        assert_eq!(boot_activity(log), Some("Booting".into()));
        assert_eq!(boot_activity(""), None);
    }

    #[test]
    fn cli_order_is_override_then_bundled_then_search() {
        let dir = tempfile::tempdir().unwrap();
        let put = |rel: &str| {
            let p = dir.path().join(rel);
            std::fs::create_dir_all(p.parent().unwrap()).unwrap();
            std::fs::write(&p, b"").unwrap();
            p
        };
        let name = format!("{CLI_NAME}{}", std::env::consts::EXE_SUFFIX);
        let searched = put(&format!("search/{CLI_NAME}"));
        let dirs = [dir.path().join("search")];
        let app = dir.path().join("app");
        assert_eq!(find_cli(None, Some(&app), &dirs), Some(searched));
        let bundled = put(&format!("app/{name}"));
        assert_eq!(find_cli(None, Some(&app), &dirs), Some(bundled));
        let explicit = put("other/cli");
        assert_eq!(find_cli(Some(explicit.clone().into()), Some(&app), &dirs), Some(explicit));
        assert_eq!(find_cli(Some("/nonexistent".into()), Some(&app), &dirs), None);
    }

    #[test]
    fn newest_managed_limactl() {
        let home = tempfile::tempdir().unwrap();
        assert_eq!(managed_limactl(home.path()), None);
        let put = |rel: &str| {
            let p = home.path().join(VM_DATA).join(rel);
            std::fs::create_dir_all(p.parent().unwrap()).unwrap();
            std::fs::write(&p, b"").unwrap();
            p
        };
        put("limactl-dist/1.9.0/bin/limactl");
        let newer = put("limactl-dist/1.10.0/bin/limactl");
        put("limactl-dist/.staging-1/bin/limactl");
        assert_eq!(managed_limactl(home.path()), Some(newer));
        let manual = put("bin/limactl");
        assert_eq!(managed_limactl(home.path()), Some(manual));
    }

    #[test]
    fn finds_tools_and_times_out() {
        let dir = tempfile::tempdir().unwrap();
        std::fs::write(dir.path().join("levelrail-cli"), b"").unwrap();
        let dirs = search_dirs(None, Some(dir.path().as_os_str().to_os_string()));
        assert_eq!(find_tool("levelrail-cli", &dirs), Some(dir.path().join("levelrail-cli")));
        let mut c = Command::new("/bin/sleep");
        c.arg("5");
        assert!(run(c, Duration::from_millis(200)).is_err());
    }
}
