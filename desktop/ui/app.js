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
// Set after a first click on Set up while disk is low; the next click proceeds.
let diskConfirmed = false;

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

async function run(fn) {
  showError("");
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

async function act(kind, label, command) {
  busy.set(kind, { ...label, since: Date.now() });
  renderLocal();
  await run(() => invoke(command, { kind }));
  busy.delete(kind);
  await loadLocal();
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

function setupVm() {
  if (report?.disk_warning && !diskConfirmed) {
    diskConfirmed = true;
    renderLocal();
    return;
  }
  diskConfirmed = false;
  act("vm", { title: "Setting up", detail: "Downloading and creating the VM. This takes several minutes." }, "local_setup");
}

function startRuntime(kind) {
  act(kind, { title: "Starting", detail: "This can take a minute." }, "local_start");
}

function localActions(kind, state) {
  const open = button("Open", "primary", () => openLocal(kind));
  const signIn = button("Sign-in file", "quiet", () => run(() => invoke("local_reveal_credentials", { kind })));
  const stop = button("Stop", "", () => act(kind, { title: "Stopping", detail: "Shutting down cleanly." }, "local_stop"));
  if (state === "running") return [open, signIn, stop];
  if (state === "stopped") return [button("Start", "primary", () => startRuntime(kind))];
  if (state === "not_set_up") return [button(diskConfirmed ? "Set up anyway" : "Set up", "primary", setupVm)];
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
  $("welcome").hidden = !w;
  $("local-section").hidden = Boolean(w);
  if (!w) return;
  $("welcome-title").textContent = w.title;
  $("welcome-detail").textContent = w.detail;
  $("welcome-command").textContent = w.command || "";
  $("welcome-command").hidden = !w.command;
  const warning = w.action === "setup_vm" ? report.disk_warning : null;
  $("welcome-warning").textContent = warning || "";
  $("welcome-warning").hidden = !warning;
  $("welcome-action").textContent = loading ? "Checking" : warning && diskConfirmed ? "Set up anyway" : WELCOME_BUTTONS[w.action];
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
      const warning = kind === "vm" && s.state === "not_set_up" && diskConfirmed ? report.disk_warning : null;
      const extra = working ? (working.progress ? setupText(working.progress) : working.detail) : warning || s.url || s.detail || about;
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
  if (vm?.title === "Setting up") {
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

$("refresh").addEventListener("click", () => {
  diskConfirmed = false;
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
