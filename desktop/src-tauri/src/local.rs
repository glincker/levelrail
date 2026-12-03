//! "This Mac": local runtimes driven through the installed CLI. Only a fixed
//! runtime name crosses IPC, so the page cannot choose programs or arguments.

use levelrail_desktop_core::config::{cli_timeout, detect_timeout, http_timeout, min_free_gib, poll_interval, setup_timeout, socket_path_max};
use levelrail_desktop_core::detect::{self, Welcome};
use levelrail_desktop_core::explain::{self, explain, Problem};
use levelrail_desktop_core::health;
use levelrail_desktop_core::lima;
use levelrail_desktop_core::local::{self, DockerAccess, Runtime, Tools};
use levelrail_desktop_core::onboard;
use levelrail_desktop_core::ports;
use levelrail_desktop_core::profile::Profile;
use serde::{Deserialize, Serialize};
use std::path::{Path, PathBuf};
use std::process::{Command, Stdio};
use std::sync::Mutex;
use std::time::{Duration, Instant};
use tauri::{AppHandle, Manager};
use tauri_plugin_opener::OpenerExt;

const APPLE_SILICON: bool = cfg!(all(target_os = "macos", target_arch = "aarch64"));
const STATUS_TIMEOUT: Duration = Duration::from_secs(20);
const HOST_AGENT_LOG: &str = "Library/Application Support/Levelrail/vm/lima/levelrail/ha.stderr.log";
const GUEST_ASSET: &str = "levelrail-linux-arm64";
const RELEASES: &str = "https://github.com/glincker/levelrail/releases/download";

#[derive(Clone, Copy, Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Kind {
    Vm,
    Dev,
}

#[derive(Serialize)]
pub struct Report {
    cli_found: bool,
    vm: Runtime,
    dev: Runtime,
    /// Host Docker access of the VM, when the CLI reports it.
    docker: Option<DockerAccess>,
    /// Present while the VM's setup is unfinished.
    vm_setup: Option<local::VmSetup>,
    disk_warning: Option<String>,
    /// Present when Lima is missing and the CLI can download it.
    lima: Option<lima::Offer>,
    /// Present only when no local runtime exists yet.
    welcome: Option<Welcome>,
    /// The VM's admin was created automatically, so its details are in a file.
    vm_account_file: bool,
    /// True while the running VM has no account yet; None when it could not be asked.
    vm_needs_account: Option<bool>,
    vm_problem: Option<Problem>,
    dev_problem: Option<Problem>,
    free_gib: Option<u64>,
    min_free_gib: u64,
}

const VM_CREDENTIALS: &str = "Library/Application Support/Levelrail/vm/admin-credentials";

fn no_cli() -> String {
    "levelrail-cli is not installed".into()
}

fn call(t: &Tools, args: &[&str], timeout: Duration) -> Result<local::Output, String> {
    let cli = t.cli.as_deref().ok_or_else(no_cli)?;
    let mut c = t.command(cli);
    c.args(args);
    local::run(c, timeout)
}

fn expect_ok(r: Result<local::Output, String>) -> Result<(), String> {
    let o = r?;
    if o.ok {
        Ok(())
    } else {
        Err(local::reason(&o.stderr))
    }
}

fn status_of(t: &Tools, kind: Kind) -> Runtime {
    full_status(t, kind).0
}

fn full_status(t: &Tools, kind: Kind) -> (Runtime, Option<DockerAccess>, Option<local::VmSetup>) {
    let unavailable = |detail: String| (Runtime::Unavailable { detail }, None, None);
    if t.cli.is_none() {
        return unavailable(no_cli());
    }
    let (args, parse): (&[&str], fn(&local::Output) -> Runtime) = match kind {
        Kind::Vm if !APPLE_SILICON => return unavailable("needs a Mac with Apple silicon".into()),
        Kind::Vm if t.limactl.is_none() => return unavailable("needs Lima, which runs the VM".into()),
        Kind::Vm => (&["vm", "status", "--json"], local::parse_vm_status),
        Kind::Dev => (&["dev", "status", "--json"], local::parse_dev_status),
    };
    match call(t, args, STATUS_TIMEOUT) {
        Ok(o) => {
            let vm = matches!(kind, Kind::Vm);
            (parse(&o), vm.then(|| local::parse_vm_docker(&o)).flatten(), vm.then(|| local::parse_vm_setup(&o)).flatten())
        }
        Err(detail) => (Runtime::Error { detail }, None, None),
    }
}

fn problem_of(r: &Runtime) -> Option<Problem> {
    match r {
        Runtime::Error { detail } | Runtime::Unavailable { detail } => Some(explain(detail)),
        _ => None,
    }
}

/// A running VM whose address is not safely held is reported as an error, so it is never offered to open.
fn check_vm_address(vm: Runtime) -> (Runtime, Option<bool>) {
    let Runtime::Running { url } = &vm else { return (vm, None) };
    if !onboard::is_vm_dashboard(url) {
        return (vm, None);
    }
    if let Some(why) = health::ipv6_block(url) {
        return (Runtime::Error { detail: why.into() }, None);
    }
    let needs = onboard::registration_open(url, http_timeout());
    (vm, needs)
}

fn lima_offer(t: &Tools) -> Option<lima::Offer> {
    if !APPLE_SILICON || t.limactl.is_some() {
        return None;
    }
    lima::parse_offer(&call(t, &lima::STATUS_ARGS, STATUS_TIMEOUT).ok()?)
}

async fn blocking<T: Send + 'static>(f: impl FnOnce() -> Result<T, String> + Send + 'static) -> Result<T, String> {
    tauri::async_runtime::spawn_blocking(f).await.map_err(|e| e.to_string())?
}

/// Every failure the page sees is plain words with the original text beside it.
async fn plain<T: Send + 'static>(f: impl FnOnce() -> Result<T, String> + Send + 'static) -> Result<T, Problem> {
    blocking(f).await.map_err(|e| explain(&e))
}

fn app_data(app: &AppHandle) -> Result<PathBuf, Problem> {
    app.path().app_data_dir().map_err(|e| explain(&e.to_string()))
}

#[tauri::command]
pub async fn local_status(app: AppHandle) -> Result<Report, String> {
    let vm_account_file = app.path().home_dir().is_ok_and(|h| h.join(VM_CREDENTIALS).is_file());
    blocking(move || {
        let t = local::discover();
        let (vm, dev, facts) = std::thread::scope(|s| {
            let vm = s.spawn(|| full_status(&t, Kind::Vm));
            let dev = s.spawn(|| status_of(&t, Kind::Dev));
            let facts = detect::gather(&t, APPLE_SILICON, min_free_gib(), detect_timeout());
            (vm.join(), dev.join(), facts)
        });
        let ((vm, docker, vm_setup), dev) = (vm.map_err(|_| "status check failed")?, dev.map_err(|_| "status check failed")?);
        let (vm, vm_needs_account) = check_vm_address(vm);
        let offer = lima_offer(&t);
        let facts = detect::Facts { lima_download: offer.is_some(), ..facts };
        Ok(Report {
            cli_found: t.cli.is_some(),
            disk_warning: detect::disk_warning(facts.free_gib, facts.min_free_gib),
            welcome: detect::welcome(&facts, &vm, &dev),
            vm_needs_account,
            vm_problem: problem_of(&vm),
            dev_problem: problem_of(&dev),
            free_gib: facts.free_gib,
            min_free_gib: facts.min_free_gib,
            vm,
            dev,
            docker,
            vm_setup,
            lima: offer,
            vm_account_file,
        })
    })
    .await
}

impl Kind {
    fn name(self) -> &'static str {
        match self {
            Kind::Vm => "vm",
            Kind::Dev => "dev",
        }
    }
}

fn call_owned(t: &Tools, args: &[String], timeout: Duration) -> Result<local::Output, String> {
    call(t, &args.iter().map(String::as_str).collect::<Vec<_>>(), timeout)
}

/// Which ports are free, who holds the others and what the CLI recommends.
#[tauri::command]
pub async fn local_ports(kind: Kind, ports: Option<ports::Choice>) -> Result<ports::Report, Problem> {
    plain(move || {
        let args = ports::report_args(kind.name(), ports.unwrap_or_default());
        ports::parse_report(&call_owned(&local::discover(), &args, STATUS_TIMEOUT)?)
    })
    .await
}

/// Saves new ports; a running instance restarts only when `confirmed`, and the CLI restores the old ones on failure.
#[tauri::command]
pub async fn local_set_ports(kind: Kind, ports: ports::Choice, confirmed: bool) -> Result<String, Problem> {
    plain(move || {
        let args = ports::set_args(kind.name(), ports, confirmed);
        // Long enough that a restart and a restore are never killed half way.
        ports::parse_change(&call_owned(&local::discover(), &args, setup_timeout())?)
    })
    .await
}

/// `dev` stays in the foreground, so it is detached and watched until it reports ready.
fn start_dev(t: &Tools, log: &Path, chosen: ports::Choice) -> Result<(), String> {
    let cli = t.cli.as_deref().ok_or_else(no_cli)?;
    if let Some(dir) = log.parent() {
        std::fs::create_dir_all(dir).map_err(|e| e.to_string())?;
    }
    let errors = std::fs::File::create(log).map_err(|e| e.to_string())?;
    let mut c = t.command(cli);
    // stdout is dropped on purpose: the first run prints the admin password there.
    c.args(ports::dev_start_args(chosen)).stdout(Stdio::null()).stderr(errors);
    #[cfg(unix)]
    std::os::unix::process::CommandExt::process_group(&mut c, 0);
    let mut child = c.spawn().map_err(|e| format!("could not start: {e}"))?;
    let deadline = Instant::now() + cli_timeout();
    while Instant::now() < deadline {
        if child.try_wait().map_err(|e| e.to_string())?.is_some() {
            return Err(local::reason(&std::fs::read_to_string(log).unwrap_or_default()));
        }
        if matches!(status_of(t, Kind::Dev), Runtime::Running { .. }) {
            std::thread::spawn(move || child.wait());
            return Ok(());
        }
        std::thread::sleep(Duration::from_secs(1));
    }
    let _ = child.kill();
    Err("the local instance did not become ready in time".into())
}

#[tauri::command]
pub async fn local_start(app: AppHandle, kind: Kind, ports: Option<ports::Choice>) -> Result<(), Problem> {
    let log = app_data(&app)?.join("dev-start.log");
    plain(move || {
        let t = local::discover();
        match kind {
            // A start may have to finish a setup, which takes as long as the first one.
            Kind::Vm => expect_ok(call(&t, &["vm", "start"], setup_timeout())),
            Kind::Dev => start_dev(&t, &log, ports.unwrap_or_default()),
        }
    })
    .await
}

#[tauri::command]
pub async fn local_stop(kind: Kind) -> Result<(), Problem> {
    plain(move || {
        let args: &[&str] = match kind {
            Kind::Vm => &["vm", "stop"],
            Kind::Dev => &["dev", "stop"],
        };
        expect_ok(call(&local::discover(), args, cli_timeout()))
    })
    .await
}

/// Turns the VM's host Docker access on or off; it applies at the next VM start.
#[tauri::command]
pub async fn local_set_docker_socket(enabled: bool) -> Result<(), Problem> {
    plain(move || {
        let value = if enabled { "on" } else { "off" };
        expect_ok(call(&local::discover(), &["vm", "set", "docker-socket", value], STATUS_TIMEOUT))
    })
    .await
}

/// Host side enforcement while host Docker access is on, beside the CLI's own watcher. The CLI
/// stops the VM when a check fails; this reports it.
pub fn watch_isolation(app: &AppHandle) {
    let mut last: Option<Instant> = None;
    let mut seen: Option<DockerAccess> = None;
    loop {
        if local::recheck_due(last.map(|t| t.elapsed()), local::recheck_interval(seen.as_ref())) {
            last = Some(Instant::now());
            let t = local::discover();
            let (_, now, _) = full_status(&t, Kind::Vm);
            let was_active = seen.as_ref().is_some_and(|d| d.active);
            if now.as_ref().is_some_and(|d| d.active) {
                // Long enough that the app never kills a check before the CLI can stop the VM.
                if let Err(why) = expect_ok(call(&t, &["vm", "recheck"], setup_timeout())) {
                    crate::notify::open_failed(app, explain(&why).message);
                }
            } else if let Some(x) = now.as_ref().and_then(|d| d.last_recheck.as_ref()).filter(|x| was_active && x.result == "fail") {
                let why = format!("The VM was stopped: isolation check failed ({})", x.detail);
                crate::notify::open_failed(app, explain(&why).message);
            }
            if now.is_some() {
                seen = now;
            }
        }
        std::thread::sleep(poll_interval());
    }
}

fn tool(program: &str, args: &[&str], timeout: Duration) -> Result<local::Output, String> {
    let mut c = Command::new(program);
    c.args(args).stdin(Stdio::null());
    let o = local::run(c, timeout)?;
    if o.ok {
        Ok(o)
    } else {
        Err(local::reason(&o.stderr))
    }
}

#[derive(Clone)]
struct Setup {
    step: u8,
    steps: u8,
    label: &'static str,
    file: Option<PathBuf>,
    total: Option<u64>,
}

static SETUP: Mutex<Option<Setup>> = Mutex::new(None);
const SETUP_STEPS: u8 = 4;

#[derive(Serialize)]
pub struct Progress {
    step: u8,
    steps: u8,
    label: &'static str,
    done: Option<u64>,
    total: Option<u64>,
    activity: Option<String>,
}

fn stage(step: u8, label: &'static str, file: Option<&Path>, total: Option<u64>) {
    report_stage(Setup { step, steps: SETUP_STEPS, label, file: file.map(Path::to_path_buf), total });
}

fn report_stage(s: Setup) {
    *SETUP.lock().unwrap() = Some(s);
}

#[tauri::command]
pub fn local_setup_progress(app: AppHandle) -> Option<Progress> {
    let s = SETUP.lock().unwrap().clone()?;
    let activity = (s.steps == SETUP_STEPS && s.step == SETUP_STEPS)
        .then(|| app.path().home_dir().ok())
        .flatten()
        .and_then(|h| std::fs::read_to_string(h.join(HOST_AGENT_LOG)).ok())
        .and_then(|log| local::boot_activity(&log));
    let done = s.file.as_ref().map(|f| std::fs::metadata(f).map(|m| m.len()).unwrap_or(0));
    Some(Progress { step: s.step, steps: s.steps, label: s.label, done, total: s.total, activity })
}

/// Downloads the control plane that matches the CLI and verifies it.
fn fetch_control_plane(t: &Tools, dir: &Path) -> Result<String, String> {
    stage(1, "Checking the release", None, None);
    let version = call(t, &["version"], STATUS_TIMEOUT)?;
    let tag = local::parse_cli_version(&version.stdout).ok_or("this CLI is not a release build; install a released levelrail-cli")?;
    std::fs::create_dir_all(dir).map_err(|e| e.to_string())?;
    let sums = tool("/usr/bin/curl", &["-fsSL", "--proto", "=https", &format!("{RELEASES}/{tag}/checksums.txt")], Duration::from_secs(60))?;
    let want = local::checksum_for(&sums.stdout, GUEST_ASSET).ok_or("the release has no checksum for the control plane")?;
    let bin: PathBuf = dir.join(format!("{GUEST_ASSET}-{tag}"));
    let path = bin.to_str().ok_or("unsupported data folder path")?;
    let matches = |p: &str| {
        tool("/usr/bin/shasum", &["-a", "256", p], Duration::from_secs(120))
            .map(|o| o.stdout.split_whitespace().next() == Some(want.as_str()))
            .unwrap_or(false)
    };
    if bin.is_file() {
        stage(3, "Verifying the download", None, None);
    }
    if !matches(path) {
        let url = format!("{RELEASES}/{tag}/{GUEST_ASSET}");
        let total = tool("/usr/bin/curl", &["-fsSIL", "--proto", "=https", &url], Duration::from_secs(60))
            .ok()
            .and_then(|o| local::content_length(&o.stdout));
        let part = bin.with_extension("part");
        let part_path = part.to_str().ok_or("unsupported data folder path")?;
        stage(2, "Downloading the control plane", Some(&part), total);
        tool("/usr/bin/curl", &["-fsSL", "--proto", "=https", "-o", part_path, &url], setup_timeout())?;
        stage(3, "Verifying the download", None, None);
        if !matches(part_path) {
            let _ = std::fs::remove_file(&part);
            return Err("the download did not match its published checksum".into());
        }
        std::fs::rename(&part, &bin).map_err(|e| e.to_string())?;
    }
    Ok(path.to_string())
}

const BOOT_STAGE: &str = "Creating and starting the VM, usually a few minutes";

fn setup_vm(t: &Tools, dir: &Path, chosen: ports::Choice) -> Result<(), String> {
    let path = fetch_control_plane(t, dir)?;
    stage(4, BOOT_STAGE, None, None);
    expect_ok(call_owned(t, &ports::vm_init_args(&path, chosen), setup_timeout()))
}

/// Deletes a half set up VM and creates it again. The CLI refuses a VM that finished setup.
fn recreate_vm(t: &Tools, dir: &Path) -> Result<(), String> {
    let path = fetch_control_plane(t, dir)?;
    stage(4, BOOT_STAGE, None, None);
    expect_ok(call(t, &["vm", "recreate", "--yes", "--control-plane-bin", &path], setup_timeout()))
}

/// Only one setup runs at a time, and its progress is cleared when it ends.
async fn exclusive(first: Setup, f: impl FnOnce() -> Result<(), String> + Send + 'static) -> Result<(), Problem> {
    {
        let mut s = SETUP.lock().unwrap();
        if s.is_some() {
            return Err(explain("setup is already running"));
        }
        *s = Some(first);
    }
    let result = plain(f).await;
    *SETUP.lock().unwrap() = None;
    result
}

fn starting(steps: u8) -> Setup {
    Setup { step: 1, steps, label: "Starting", file: None, total: None }
}

/// Has the CLI download the pinned Lima. The page asks the person before calling this.
#[tauri::command]
pub async fn local_install_lima() -> Result<(), Problem> {
    exclusive(starting(1), || {
        let t = local::discover();
        let offer = lima_offer(&t).ok_or("there is nothing to download")?;
        report_stage(Setup { step: 1, steps: 1, label: "Downloading and checking Lima", file: Some(offer.part_path), total: Some(offer.bytes) });
        expect_ok(call(&t, &lima::INSTALL_ARGS, setup_timeout()))
    })
    .await
}

#[tauri::command]
pub async fn local_setup(app: AppHandle, ports: Option<ports::Choice>) -> Result<(), Problem> {
    let dir = app_data(&app)?.join("downloads");
    exclusive(starting(SETUP_STEPS), move || setup_vm(&local::discover(), &dir, ports.unwrap_or_default())).await
}

/// The page asks the person before calling this.
#[tauri::command]
pub async fn local_recreate_vm(app: AppHandle) -> Result<(), Problem> {
    let dir = app_data(&app)?.join("downloads");
    exclusive(starting(SETUP_STEPS), move || recreate_vm(&local::discover(), &dir)).await
}

/// Held from the window check to window creation so a double click opens once.
static OPENING: Mutex<()> = Mutex::new(());

/// Opens the local dashboard. The text, when present, is a note for the user.
#[tauri::command]
pub async fn local_open(app: AppHandle, kind: Kind) -> Result<Option<Problem>, Problem> {
    let home = app.path().home_dir().map_err(|e| explain(&e.to_string()))?;
    plain(move || open_local(&app, kind, &home)).await
}

fn open_local(app: &AppHandle, kind: Kind, home: &Path) -> Result<Option<Problem>, String> {
    let _one = OPENING.lock().unwrap_or_else(|e| e.into_inner());
    let tools = local::discover();
    let Runtime::Running { url } = status_of(&tools, kind) else {
        return Err("it is not running".into());
    };
    let (id, name) = match kind {
        Kind::Vm => ("local-vm", "This Mac"),
        Kind::Dev => ("local-dev", "This Mac (developer mode)"),
    };
    let profile = Profile { id: id.into(), name: name.into(), origin: url };
    // Checked before any request or window, so a squatter never sees the page or the setup code.
    if matches!(kind, Kind::Vm) {
        if let Some(why) = health::ipv6_block(&profile.origin) {
            return Err(why.into());
        }
    }
    // The port can change between runs, and an old window would stay pinned to the old origin.
    if let Some(w) = app.get_webview_window(&format!("dashboard-{id}")) {
        if w.url().map(|u| !levelrail_desktop_core::nav::is_same_origin(&profile.origin, &u)).unwrap_or(true) {
            let _ = w.destroy();
        } else {
            return crate::window::open_dashboard(app, &profile).map(|_| None);
        }
    }
    health::probe(&profile.origin, http_timeout()).map_err(|why| format!("{} is not reachable: {why}", profile.origin))?;
    // Only the managed VM, and only while nobody has registered; remote profiles never come here.
    let unclaimed = matches!(kind, Kind::Vm) && onboard::is_vm_dashboard(&profile.origin) && onboard::needs_setup(&profile.origin, http_timeout());
    if !unclaimed {
        return crate::window::open_dashboard(app, &profile).map(|_| None);
    }
    match onboard::fetch_vm_token(&tools, home, socket_path_max(), STATUS_TIMEOUT) {
        Ok(token) => {
            let link = token.login_url(&profile.origin).ok_or("unexpected dashboard address")?;
            crate::window::open_at(app, &profile, link).map(|_| None)
        }
        Err(why) => {
            crate::window::open_dashboard(app, &profile)?;
            Ok(Some(explain::setup_code_missing(why)))
        }
    }
}

/// Shows the first sign in file in the file manager; its content never enters the page.
#[tauri::command]
pub fn local_reveal_credentials(app: AppHandle, kind: Kind) -> Result<(), Problem> {
    reveal_credentials(&app, kind).map_err(|e| explain(&e))
}

fn reveal_credentials(app: &AppHandle, kind: Kind) -> Result<(), String> {
    let home = app.path().home_dir().map_err(|e| e.to_string())?;
    let file = match kind {
        Kind::Vm => home.join(VM_CREDENTIALS),
        Kind::Dev => {
            let o = call(&local::discover(), &["dev", "status", "--json"], STATUS_TIMEOUT)?;
            let v: serde_json::Value = serde_json::from_str(&o.stdout).map_err(|e| e.to_string())?;
            PathBuf::from(v.get("admin_file").and_then(|f| f.as_str()).ok_or("start it first")?)
        }
    };
    if !file.is_file() {
        return Err("this runtime has no sign in file. Press Open to create your account or sign in".into());
    }
    app.opener().reveal_item_in_dir(file).map_err(|e| e.to_string())
}
