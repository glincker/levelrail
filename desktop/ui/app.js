const invoke = window.__TAURI__.core.invoke;
const $ = (id) => document.getElementById(id);
const LOCAL = [
  { kind: "vm", title: "Private VM", about: "Runs apps in an isolated Linux VM. No Docker Desktop needed. Experimental." },
  { kind: "dev", title: "Developer mode", about: "Uses the Docker you already have. Needs a control plane binary." },
];
const LABELS = { running: "Running", stopped: "Stopped", not_set_up: "Not set up", unavailable: "Unavailable", error: "Problem" };
const busy = new Map();
if (navigator.userAgent.includes("Mac")) document.documentElement.classList.add("mac");
let report = null;
let loading = false;
let profileCount = null;
// The open ports panel: which runtime, why, what was found and what the fields hold.
let panel = null;
// Set after a first click on Set up when there is something to agree to; the next click proceeds.
let setupConfirmed = false;

function el(tag, cls, text) {
  const node = document.createElement(tag);
  if (cls) node.className = cls;
  if (text) node.textContent = text;
  return node;
}

function button(text, cls, onClick) {
  const b = el("button", cls, text);
  b.type = "button";
  b.addEventListener("click", onClick);
  return b;
}

function showError(message) {
  $("error").textContent = message;
  $("error").hidden = !message;
}

function showNotice(message) {
  $("notice").textContent = message;
  $("notice").hidden = !message;
}

async function run(fn) {
  showError("");
  showNotice("");
  try {
    await fn();
  } catch (e) {
    showError(String(e));
  }
}

function row(dot, title, detail, actions) {
  const li = el("li");
  const info = el("div", "info");
  info.append(el("div", "name", title), el("div", "detail", detail));
  const bar = el("div", "actions");
  bar.append(...actions);
  li.append(el("span", "dot " + dot), info, bar);
  return li;
}

async function whileBusy(kind, label, fn) {
  busy.set(kind, { ...label, since: Date.now() });
  renderLocal();
  await run(fn);
  busy.delete(kind);
  const error = $("error").textContent;
  const notice = $("notice").textContent;
  await loadLocal();
  // The status reload must not hide what the action said.
  showError(error);
  showNotice(notice);
}

function act(kind, label, command, extra) {
  return whileBusy(kind, label, () => invoke(command, { kind, ...extra }));
}

function elapsed(since) {
  const s = Math.floor((Date.now() - since) / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
}

function megabytes(n) {
  return `${Math.round(n / 1048576)} MB`;
}

function setupText(p) {
  const head = `Step ${p.step} of ${p.steps}: ${p.label}`;
  if (p.done == null) return p.activity ? `${head}. Now: ${p.activity}` : head;
  return p.total ? `${head}, ${megabytes(p.done)} of ${megabytes(p.total)} (${Math.min(100, Math.floor((p.done * 100) / p.total))}%)` : `${head}, ${megabytes(p.done)}`;
}

function progress(p) {
  if (p && p.done != null && p.total) {
    const meter = el("progress", "meter");
    meter.max = p.total;
    meter.value = p.done;
    meter.setAttribute("aria-label", "Download progress");
    return meter;
  }
  const bar = el("div", "progress");
  bar.setAttribute("role", "progressbar");
  bar.setAttribute("aria-label", "Working");
  bar.append(el("span"));
  return bar;
}

async function openLocal(kind) {
  await run(async () => {
    const notice = await invoke("local_open", { kind });
    if (notice) showError(notice);
  });
}

// What a person should know before Set up: low disk, and a download that has not happened yet.
function setupNotice() {
  const lima = report?.lima;
  const download = lima && `Lima ${lima.version} runs the VM and is not installed. About ${megabytes(lima.bytes)} will be downloaded from the Lima project's release and checked before use.`;
  return [report?.disk_warning, download].filter(Boolean).join(" ") || null;
}

function setupLabel(fallback) {
  if (!setupConfirmed) return fallback;
  return report?.lima ? "Download Lima" : "Set up anyway";
}

function setupVm() {
  if (setupNotice() && !setupConfirmed) {
    setupConfirmed = true;
    renderLocal();
    return;
  }
  setupConfirmed = false;
  if (report?.lima) return installLima();
  return chooseSetupPorts();
}

function chooseSetupPorts() {
  return run(async () => openPorts("vm", "setup", await invoke("local_ports", { kind: "vm" })));
}

async function installLima() {
  await whileBusy("vm", { title: "Getting Lima", detail: "Downloading and checking it.", polls: true }, () => invoke("local_install_lima"));
  // A new Mac goes straight on to the VM; an existing one only needed limactl back.
  if (!report?.lima && report?.vm.state === "not_set_up") await chooseSetupPorts();
}

const STARTING = { title: "Starting", detail: "This can take a minute." };

// A first start, or a saved port that is now taken, is shown before anything starts.
function startRuntime(kind) {
  run(async () => {
    const found = await invoke("local_ports", { kind }).catch(() => null);
    const conflict = found?.roles.some((r) => r.recommended !== r.requested);
    if (found && (conflict || (kind === "dev" && !found.exists))) return openPorts(kind, found.exists ? "fix" : "first", found);
    act(kind, STARTING, "local_start");
  });
}

const PORT_KEYS = { dashboard: "dashboard", app_http: "http", app_https: "https" };
const PORT_STATES = { free: "free", in_use: "in use", denied: "not allowed", too_low: "too low", yours: "held by this instance" };
const PORT_MODES = {
  setup: { heading: "Choose ports, then set up", apply: "Set up" },
  first: { heading: "Choose ports, then start", apply: "Start" },
  fix: { heading: "A saved port is taken", apply: "Save and start" },
  change: { heading: "Change ports", apply: "Save" },
};
function openPorts(kind, mode, found) {
  const values = Object.fromEntries(found.roles.map((r) => [PORT_KEYS[r.role], r.recommended || r.requested]));
  panel = { kind, mode, found, values, confirming: false, checking: false };
  renderPorts();
  $("ports").scrollIntoView({ block: "nearest" });
  $("ports-apply").focus();
}

function closePorts() {
  panel = null;
  renderPorts();
}

function portDetail(r) {
  const held = r.state === "in_use" ? ` by ${r.holder || "an unknown program"}` : "";
  const text = `${r.current ? "Now" : "Asked"} ${r.current || r.requested}: ${PORT_STATES[r.state] || r.state}${held}`;
  return r.recommended === r.requested ? text : `${text}. Recommended: ${r.recommended || "none found"}`;
}

function portRow(r) {
  const key = PORT_KEYS[r.role];
  const li = el("li");
  const info = el("div", "info");
  const detail = el("div", "detail", portDetail(r));
  detail.id = `port-${key}-detail`;
  info.append(el("div", "name", r.label), detail);
  const input = el("input");
  input.type = "number";
  input.min = panel.found.min_port;
  input.max = 65535;
  input.value = panel.values[key] || "";
  input.setAttribute("aria-label", `${r.label} port`);
  input.setAttribute("aria-describedby", detail.id);
  input.addEventListener("input", () => {
    panel.values[key] = Number(input.value);
    if (panel.confirming) {
      panel.confirming = false;
      renderPortButtons();
    }
  });
  li.append(el("span", "dot " + (["free", "yours"].includes(r.state) ? "online" : "offline")), info, input);
  return li;
}

function renderPortButtons() {
  const mode = PORT_MODES[panel.mode];
  $("ports-apply").textContent = panel.checking ? "Checking" : panel.confirming ? "Restart now" : mode.apply;
  $("ports-apply").disabled = panel.checking || busy.has(panel.kind);
  $("ports-check").disabled = panel.checking;
  $("ports-warning").textContent = "Levelrail and the apps running in it restart briefly. If the dashboard does not come back on the new ports, the old ports are restored.";
  $("ports-warning").hidden = !panel.confirming;
}

function renderPorts() {
  renderWelcome();
  $("ports").hidden = !panel;
  if (!panel) return;
  $("ports-heading").textContent = `${LOCAL.find((l) => l.kind === panel.kind).title}: ${PORT_MODES[panel.mode].heading}`;
  $("ports-rows").replaceChildren(...panel.found.roles.map(portRow));
  $("ports-notes").replaceChildren(...panel.found.notes.map((n) => el("li", "", n)));
  renderPortButtons();
}

// Asks the CLI about the typed ports; true when every one of them can be used.
async function checkPorts() {
  const current = panel;
  current.checking = true;
  renderPortButtons();
  try {
    const found = await invoke("local_ports", { kind: current.kind, ports: current.values });
    if (panel !== current) return false;
    current.found = found;
    return found.roles.every((r) => r.recommended === r.requested);
  } finally {
    current.checking = false;
    if (panel === current) renderPorts();
  }
}

async function applyPorts() {
  const current = panel;
  if (!current || !(await checkPorts()) || panel !== current) return;
  const { kind, mode, values } = current;
  if (mode === "change" && current.found.running && !current.confirming) {
    current.confirming = true;
    renderPortButtons();
    return;
  }
  const confirmed = current.confirming;
  closePorts();
  if (mode === "setup") return act(kind, { title: "Setting up", detail: "Downloading and creating the VM. This takes several minutes.", polls: true }, "local_setup", { ports: values });
  if (mode === "first" && kind === "dev") return act(kind, STARTING, "local_start", { ports: values });
  const label = confirmed ? { title: "Changing ports", detail: "Restarting and checking the dashboard." } : STARTING;
  return whileBusy(kind, label, async () => {
    const message = await invoke("local_set_ports", { kind, ports: values, confirmed });
    if (mode === "change") showNotice(message);
    else await invoke("local_start", { kind });
  });
}

function changePorts(kind) {
  run(async () => openPorts(kind, "change", await invoke("local_ports", { kind })));
}

// A VM made without registration has a file with its admin; newer ones have none.
function hasSignInFile(kind) {
  return kind !== "vm" || Boolean(report?.vm_account_file);
}

const AUTO_ACCOUNT = "This VM already has an admin account that was created for you. Open, then sign in with the details in the sign-in file.";

function localActions(kind, state) {
  const open = button("Open", "primary", () => openLocal(kind));
  const signIn = button("Sign-in file", "quiet", () => run(() => invoke("local_reveal_credentials", { kind })));
  const stop = button("Stop", "", () => act(kind, { title: "Stopping", detail: "Shutting down cleanly." }, "local_stop"));
  const ports = button("Ports", "quiet", () => changePorts(kind));
  if (state === "running") return hasSignInFile(kind) ? [open, signIn, ports, stop] : [open, ports, stop];
  if (state === "stopped") return [button("Start", "primary", () => startRuntime(kind)), ports];
  if (state === "not_set_up" || (kind === "vm" && report.lima)) return [button(setupLabel("Set up"), "primary", setupVm)];
  if (state === "error" && kind === "vm") return [stop];
  return [];
}

const WELCOME_BUTTONS = { setup_vm: "Set up this Mac", start_dev: "Start developer mode", install: "Check again", add_server: "Add a server" };

function welcomeAction(action) {
  if (action === "setup_vm") return setupVm();
  if (action === "start_dev") return startRuntime("dev");
  if (action === "add_server") return $("url").focus();
  return loadLocal();
}

// First run only: no servers, no local runtime and nothing in progress.
function renderWelcome() {
  const w = profileCount === 0 && busy.size === 0 ? report?.welcome : null;
  // The port panel replaces the welcome card while open, so there is one next step.
  $("welcome").hidden = !w || panel !== null;
  $("local-section").hidden = Boolean(w);
  if (!w) return;
  $("welcome-title").textContent = w.title;
  $("welcome-detail").textContent = w.detail;
  $("welcome-command").textContent = w.command || "";
  $("welcome-command").hidden = !w.command;
  const warning = w.action === "setup_vm" ? setupNotice() : null;
  $("welcome-warning").textContent = warning || "";
  $("welcome-warning").hidden = !warning;
  $("welcome-action").textContent = loading ? "Checking" : warning ? setupLabel(WELCOME_BUTTONS[w.action]) : WELCOME_BUTTONS[w.action];
  $("welcome-action").disabled = loading;
  $("welcome-action").onclick = () => welcomeAction(w.action);
  $("welcome-checks").replaceChildren(
    ...w.checks.map((c) => {
      const li = el("li");
      const info = el("div", "info");
      info.append(el("div", "name", c.label), el("div", "detail", c.detail));
      li.append(el("span", "dot " + (c.ok ? "online" : "unknown")), info);
      return li;
    }),
  );
}

function dockerText(d) {
  let text = "Off.";
  if (d.enabled && d.active) text = `On now, isolation reduced. Socket: ${d.host_path}. Run levelrail-cli vm docker-context to set up the docker command.`;
  else if (d.enabled) text = "Turns on at the next VM start.";
  else if (d.active) text = "Still on. Stop and start the VM to turn it off.";
  const x = d.last_recheck;
  if (x?.result === "fail") text += ` The last isolation check failed (${x.detail}) and the VM was stopped.`;
  if (d.recheck_stale) text += " No recent isolation check, stop and start the VM.";
  return text;
}

function renderDocker() {
  const d = report?.docker;
  $("docker-access").hidden = !d;
  if (!d) return;
  $("docker-toggle").checked = d.enabled;
  $("docker-toggle").disabled = busy.has("vm");
  $("docker-state").textContent = dockerText(d);
}

function renderLocal() {
  renderWelcome();
  renderDocker();
  const list = $("local");
  if (!report) {
    list.replaceChildren(row("unknown", "Checking this Mac", "", []));
    return;
  }
  $("cli-help").hidden = report.cli_found;
  list.replaceChildren(
    ...LOCAL.map(({ kind, title, about }) => {
      const s = report[kind];
      const working = busy.get(kind);
      const status = working ? working.title : LABELS[s.state];
      const warning = kind === "vm" && setupConfirmed ? setupNotice() : null;
      const account = kind === "vm" && s.state === "running" && report.vm_account_file ? AUTO_ACCOUNT : null;
      const extra = working ? (working.progress ? setupText(working.progress) : working.detail) : warning || account || s.url || s.detail || about;
      const dot = working ? "busy" : { running: "online", error: "offline" }[s.state] || "unknown";
      const li = row(dot, title, extra, working ? [el("span", "timer", elapsed(working.since))] : localActions(kind, s.state));
      li.querySelector(".name").append(el("span", "pill " + dot, status));
      if (working) {
        li.classList.add("working");
        li.append(progress(working.progress));
      }
      return li;
    }),
  );
}

// Updates the busy rows in place, so the indeterminate animation is not restarted each second.
async function tick() {
  const vm = busy.get("vm");
  if (vm?.polls) {
    const next = await invoke("local_setup_progress").catch(() => null);
    if (next && busy.get("vm") === vm) {
      const changed = vm.progress?.step !== next.step || (vm.progress?.total ?? null) !== next.total;
      vm.progress = next;
      if (changed) renderLocal();
    }
  }
  const working = LOCAL.map(({ kind }) => busy.get(kind)).filter(Boolean);
  document.querySelectorAll("#local li.working").forEach((li, i) => {
    const w = working[i];
    if (!w) return;
    li.querySelector(".timer").textContent = elapsed(w.since);
    if (w.progress) li.querySelector(".detail").textContent = setupText(w.progress);
    const meter = li.querySelector("progress");
    if (meter && w.progress?.done != null) meter.value = w.progress.done;
  });
}
setInterval(tick, 1000);

async function loadLocal() {
  if (loading) return;
  loading = true;
  renderWelcome();
  await run(async () => {
    report = await invoke("local_status");
  });
  loading = false;
  renderLocal();
}

function renderProfiles(profiles) {
  const changed = profileCount !== profiles.length;
  profileCount = profiles.length;
  if (changed) renderLocal();
  $("empty").hidden = profiles.length > 0;
  $("profiles").replaceChildren(
    ...profiles.map((p) =>
      row(p.status, p.name, p.name === p.origin ? p.status : p.origin + " · " + p.status, [
        button("Open", "primary", () => run(() => invoke("open_dashboard", { id: p.id }))),
        button("Remove", "quiet", () => run(() => invoke("remove_profile", { id: p.id }).then(renderProfiles))),
      ]),
    ),
  );
}

$("ports-form").addEventListener("submit", (ev) => {
  ev.preventDefault();
  run(applyPorts);
});
$("ports-check").addEventListener("click", () => run(checkPorts));
$("ports-cancel").addEventListener("click", closePorts);

$("refresh").addEventListener("click", () => {
  setupConfirmed = false;
  run(() => invoke("refresh_all").then(renderProfiles));
  loadLocal();
});

$("docker-toggle").addEventListener("change", async (ev) => {
  const box = ev.target;
  box.disabled = true;
  await run(() => invoke("local_set_docker_socket", { enabled: box.checked }));
  await loadLocal();
  renderLocal();
});

$("add").addEventListener("submit", (ev) => {
  ev.preventDefault();
  run(async () => {
    renderProfiles(await invoke("add_profile", { name: $("name").value, url: $("url").value }));
    ev.target.reset();
  });
});

renderLocal();
invoke("list_profiles").then(renderProfiles, (e) => showError(String(e)));
loadLocal();
// Remote status is polled natively; this only repaints it. Failures here must not clear a user error.
setInterval(() => invoke("list_profiles").then(renderProfiles, () => {}), 5000);
