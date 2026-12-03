//! First run detection: what this computer has, and the one thing to do next.

use crate::local::{self, Runtime, Tools};
use serde::Serialize;
use std::path::{Path, PathBuf};
use std::process::Command;
use std::time::{Duration, Instant};

pub const INSTALL_CLI: &str = "curl -fsSL https://raw.githubusercontent.com/glincker/levelrail/main/install-cli.sh | sh";
pub const INSTALL_LIMA: &str = "brew install lima";
pub const INSTALL_BREW: &str = "/bin/bash -c \"$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/HEAD/install.sh)\"";
const VM_SETTINGS: &str = "Library/Application Support/Levelrail/vm/settings.json";
const DEV_ADMIN_FILE: &str = "local-admin.json";

#[derive(Debug, Clone)]
pub struct Facts {
    pub apple_silicon: bool,
    pub cli: bool,
    pub lima: bool,
    /// The CLI can download Lima itself.
    pub lima_download: bool,
    pub brew: bool,
    pub docker: bool,
    pub control_plane: bool,
    pub free_gib: Option<u64>,
    pub min_free_gib: u64,
    pub vm_exists: bool,
    pub dev_exists: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize)]
#[serde(rename_all = "snake_case")]
pub enum Action {
    SetupVm,
    StartDev,
    Install,
    AddServer,
}

#[derive(Debug, Clone, Serialize)]
pub struct Check {
    pub label: &'static str,
    pub ok: bool,
    pub detail: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct Welcome {
    pub action: Action,
    pub title: &'static str,
    pub detail: String,
    /// Exact command that installs the missing prerequisite.
    pub command: Option<&'static str>,
    pub checks: Vec<Check>,
}

/// Warning shown before VM setup; unknown free space stays silent.
pub fn disk_warning(free_gib: Option<u64>, min_gib: u64) -> Option<String> {
    let free = free_gib.filter(|f| *f < min_gib)?;
    Some(format!("Only {free} GiB of disk is free and at least {min_gib} GiB is recommended. Setting up the VM may fail or fill the disk."))
}

/// First run means no local runtime exists yet. A broken one is not a first run.
pub fn is_first_run(f: &Facts, vm: &Runtime, dev: &Runtime) -> bool {
    let vm_absent = match vm {
        Runtime::NotSetUp => true,
        Runtime::Unavailable { .. } => !f.vm_exists,
        _ => false,
    };
    vm_absent && !f.dev_exists && !matches!(dev, Runtime::Running { .. })
}

type Step = (Action, &'static str, String, Option<&'static str>);

fn install(title: &'static str, detail: &str, command: &'static str) -> Step {
    (Action::Install, title, detail.into(), Some(command))
}

fn recommend(f: &Facts) -> Step {
    if f.apple_silicon {
        if f.cli && !f.lima && f.lima_download {
            return (Action::SetupVm, "Run Levelrail on this Mac", "Creates a private Linux VM that listens on this computer only. It needs Lima, which Levelrail downloads after you confirm.".into(), None);
        }
        return match (f.cli, f.lima, f.brew) {
            (false, _, _) => install("Install the Levelrail command line tool", "Run this in Terminal, then check again.", INSTALL_CLI),
            (true, false, true) => install("Install Lima", "Lima runs the private VM. Run this in Terminal, then check again.", INSTALL_LIMA),
            (true, false, false) => install("Install Homebrew", "Lima installs with Homebrew. Run this in Terminal, then brew install lima, then check again.", INSTALL_BREW),
            (true, true, _) => (Action::SetupVm, "Run Levelrail on this Mac", "Creates a private Linux VM that listens on this computer only. It takes several minutes.".into(), None),
        };
    }
    if f.cli && f.docker && f.control_plane {
        return (Action::StartDev, "Start developer mode", "Runs Levelrail on this computer with the Docker you already have.".into(), None);
    }
    (Action::AddServer, "Connect to a Levelrail server", "The private VM needs a Mac with Apple silicon. Add the address of a server you already run.".into(), None)
}

fn check(label: &'static str, ok: bool, yes: &str, no: String) -> Check {
    Check { label, ok, detail: if ok { yes.into() } else { no } }
}

fn checks(f: &Facts) -> Vec<Check> {
    let disk = match f.free_gib {
        Some(g) => Check { label: "Free disk", ok: g >= f.min_free_gib, detail: format!("{g} GiB free, {} GiB recommended", f.min_free_gib) },
        None => Check { label: "Free disk", ok: false, detail: "could not be measured".into() },
    };
    vec![
        check("Apple silicon", f.apple_silicon, "yes", "no, the private VM is not available".into()),
        check("levelrail-cli", f.cli, "installed", format!("missing: {INSTALL_CLI}")),
        check("Lima", f.lima, "installed", if f.lima_download { "missing, can be downloaded here".into() } else { format!("missing: {INSTALL_LIMA}") }),
        check("Docker", f.docker, "answering", "not answering (only developer mode needs it)".into()),
        disk,
        check("Existing VM", f.vm_exists, "found", "none".into()),
        check("Developer instance", f.dev_exists, "found", "none".into()),
    ]
}

pub fn welcome(f: &Facts, vm: &Runtime, dev: &Runtime) -> Option<Welcome> {
    if !is_first_run(f, vm, dev) {
        return None;
    }
    let (action, title, detail, command) = recommend(f);
    Some(Welcome { action, title, detail, command, checks: checks(f) })
}

/// Available space from `df -Pk` output, read relative to the capacity column.
pub fn parse_df_free_gib(stdout: &str) -> Option<u64> {
    let cols: Vec<&str> = stdout.lines().nth(1)?.split_whitespace().collect();
    let cap = cols.iter().position(|c| c.ends_with('%'))?;
    let kib: u64 = cols.get(cap.checked_sub(1)?)?.parse().ok()?;
    Some(kib / (1024 * 1024))
}

fn free_gib(path: &Path, timeout: Duration) -> Option<u64> {
    let mut c = Command::new("/bin/df");
    c.arg("-Pk").arg(path);
    let o = local::run(c, timeout).ok().filter(|o| o.ok)?;
    parse_df_free_gib(&o.stdout)
}

pub fn docker_sockets(home: Option<&Path>, docker_host: Option<&str>) -> Vec<PathBuf> {
    // An explicit unix DOCKER_HOST is the only socket the docker tools would use.
    if let Some(p) = docker_host.and_then(|h| h.strip_prefix("unix://")) {
        return vec![PathBuf::from(p)];
    }
    let mut v = vec![PathBuf::from("/var/run/docker.sock")];
    if let Some(h) = home {
        v.extend([".docker/run/docker.sock", ".orbstack/run/docker.sock", ".colima/default/docker.sock"].map(|s| h.join(s)));
    }
    v
}

#[cfg(unix)]
fn ping(path: &Path, timeout: Duration) -> bool {
    use std::io::{Read, Write};
    let Ok(mut s) = std::os::unix::net::UnixStream::connect(path) else { return false };
    if s.set_read_timeout(Some(timeout)).is_err() || s.set_write_timeout(Some(timeout)).is_err() {
        return false;
    }
    if s.write_all(b"GET /_ping HTTP/1.0\r\nHost: docker\r\n\r\n").is_err() {
        return false;
    }
    let mut head = [0u8; 12];
    s.read_exact(&mut head).is_ok() && head.starts_with(b"HTTP/1.") && head.ends_with(b" 200")
}

#[cfg(not(unix))]
fn ping(_: &Path, _: Duration) -> bool {
    false
}

/// True when any socket answers a ping before the deadline.
pub fn docker_answers(sockets: Vec<PathBuf>, timeout: Duration) -> bool {
    let (tx, rx) = std::sync::mpsc::channel();
    for p in sockets {
        let tx = tx.clone();
        // Connecting has no timeout of its own, so a stuck socket is left behind on its thread.
        std::thread::spawn(move || {
            let _ = tx.send(ping(&p, timeout));
        });
    }
    drop(tx);
    let deadline = Instant::now() + timeout;
    while let Ok(ok) = rx.recv_timeout(deadline.saturating_duration_since(Instant::now())) {
        if ok {
            return true;
        }
    }
    false
}

fn dev_data_dir(t: &Tools, timeout: Duration) -> Option<PathBuf> {
    let mut c = t.command(t.cli.as_deref()?);
    c.args(["dev", "status", "--json"]);
    let o = local::run(c, timeout).ok().filter(|o| o.ok)?;
    let v: serde_json::Value = serde_json::from_str(&o.stdout).ok()?;
    Some(PathBuf::from(v.get("data_dir")?.as_str()?))
}

/// Gathers the facts. Every probe is bounded by `timeout`.
pub fn gather(t: &Tools, apple_silicon: bool, min_free_gib: u64, timeout: Duration) -> Facts {
    let home = std::env::var_os("HOME").map(PathBuf::from);
    let dirs = local::search_dirs(home.as_deref(), Some(t.path.clone()));
    let beside = t.cli.as_deref().and_then(Path::parent).map(|d| d.join("levelrail"));
    let explicit = std::env::var_os("APP_DEV_CONTROL_PLANE_BIN").map(PathBuf::from);
    let control_plane = explicit.or(beside).is_some_and(|p| p.is_file()) || local::find_tool("levelrail", &dirs).is_some();
    let sockets = docker_sockets(home.as_deref(), std::env::var("DOCKER_HOST").ok().as_deref());
    let root = home.clone().unwrap_or_else(|| PathBuf::from("/"));
    let (docker, free, dev_dir) = std::thread::scope(|s| {
        let docker = s.spawn(|| docker_answers(sockets, timeout));
        let free = s.spawn(|| free_gib(&root, timeout));
        let dev = s.spawn(|| dev_data_dir(t, timeout));
        (docker.join().unwrap_or(false), free.join().unwrap_or(None), dev.join().unwrap_or(None))
    });
    Facts {
        apple_silicon,
        cli: t.cli.is_some(),
        lima: t.limactl.is_some(),
        lima_download: false,
        brew: local::find_tool("brew", &dirs).is_some(),
        docker,
        control_plane,
        free_gib: free,
        min_free_gib,
        vm_exists: home.as_deref().is_some_and(|h| h.join(VM_SETTINGS).is_file()),
        dev_exists: dev_dir.is_some_and(|d| d.join(DEV_ADMIN_FILE).is_file()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn mac() -> Facts {
        Facts { apple_silicon: true, cli: true, lima: true, lima_download: false, brew: true, docker: false, control_plane: false, free_gib: Some(100), min_free_gib: 10, vm_exists: false, dev_exists: false }
    }

    fn first(f: &Facts) -> Welcome {
        welcome(f, &Runtime::NotSetUp, &Runtime::Stopped).unwrap()
    }

    #[test]
    fn recommends_one_next_step() {
        assert_eq!(first(&mac()).action, Action::SetupVm);
        assert_eq!(first(&Facts { cli: false, lima: false, ..mac() }).command, Some(INSTALL_CLI));
        assert_eq!(first(&Facts { lima: false, ..mac() }).command, Some(INSTALL_LIMA));
        assert_eq!(first(&Facts { lima: false, brew: false, ..mac() }).command, Some(INSTALL_BREW));
        assert_eq!(first(&Facts { lima: false, brew: false, lima_download: true, ..mac() }).action, Action::SetupVm);
        let intel = Facts { apple_silicon: false, ..mac() };
        assert_eq!(first(&intel).action, Action::AddServer);
        assert_eq!(first(&Facts { docker: true, control_plane: true, ..intel }).action, Action::StartDev);
    }

    #[test]
    fn existing_runtimes_are_not_a_first_run() {
        let url = || Runtime::Running { url: "http://127.0.0.1:1".into() };
        assert!(welcome(&mac(), &Runtime::Stopped, &Runtime::Stopped).is_none());
        assert!(welcome(&mac(), &Runtime::Error { detail: "x".into() }, &Runtime::Stopped).is_none());
        assert!(welcome(&mac(), &Runtime::NotSetUp, &url()).is_none());
        assert!(welcome(&Facts { dev_exists: true, ..mac() }, &Runtime::NotSetUp, &Runtime::Stopped).is_none());
        let gone = Runtime::Unavailable { detail: "no cli".into() };
        assert!(welcome(&Facts { cli: false, vm_exists: true, ..mac() }, &gone, &gone).is_none());
        assert!(welcome(&Facts { cli: false, ..mac() }, &gone, &gone).is_some());
    }

    #[test]
    fn disk_threshold_and_df() {
        assert!(disk_warning(Some(9), 10).is_some());
        assert!(disk_warning(Some(10), 10).is_none());
        assert!(disk_warning(None, 10).is_none());
        let df = "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/disk3s5 970000000 1 41943040 96% /System/Volumes/Data\n";
        assert_eq!(parse_df_free_gib(df), Some(40));
        assert_eq!(parse_df_free_gib("nonsense"), None);
    }

    #[cfg(unix)]
    #[test]
    fn docker_ping_answers_or_times_out() {
        use std::io::{Read, Write};
        use std::os::unix::net::UnixListener;
        let dir = tempfile::tempdir().unwrap();
        let good = dir.path().join("g.sock");
        let l = UnixListener::bind(&good).unwrap();
        std::thread::spawn(move || {
            let (mut s, _) = l.accept().unwrap();
            let _ = s.read(&mut [0u8; 128]);
            s.write_all(b"HTTP/1.0 200 OK\r\n\r\nOK").unwrap();
        });
        assert!(docker_answers(vec![dir.path().join("missing"), good], Duration::from_secs(2)));
        let silent = dir.path().join("s.sock");
        let _keep = UnixListener::bind(&silent).unwrap();
        let started = Instant::now();
        assert!(!docker_answers(vec![silent], Duration::from_millis(200)));
        assert!(started.elapsed() < Duration::from_secs(2));
        assert_eq!(docker_sockets(None, Some("unix:///x.sock")), vec![PathBuf::from("/x.sock")]);
    }
}
