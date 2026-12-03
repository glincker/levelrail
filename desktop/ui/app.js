const invoke = window.__TAURI__.core.invoke;
const { home, pickKind, megabytes, elapsed, GUIDE } = window.LevelrailHome;
const $ = (id) => document.getElementById(id);
const DEV_ABOUT = "For developers. Runs Levelrail directly with the Docker you already have, and needs a control plane binary.";
const LABELS = { running: "Running", stopped: "Stopped", not_set_up: "Not set up", busy: "Busy", unavailable: "Unavailable", error: "Problem" };
const FOCUS_REFRESH_MS = 5000;
const BUSY_REFRESH_MS = 5000;
if (navigator.userAgent.includes("Mac")) document.documentElement.classList.add("mac");

let report = null;
let loading = null;
let loadedAt = 0;
let profiles = [];
// Work in flight and the last failed action, per runtime ("vm" or "dev").
const busy = new Map();
const failures = new Map();
// The open ports panel: which runtime, why, what was found and what the fields hold.
let panel = null;
let conflict = null;
let confirmDisk = false;
let confirmRecreate = false;
let fixTried = false;
let opening = false;
// Something worth saying on the home card without changing its state.
let note = null;
// Signatures of rebuilt lists, so an unchanged list keeps focus and animations.
const drawn = {};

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

function setText(id, text) {
  const node = $(id);
  if (node.textContent !== text) node.textContent = text;
}

function changed(key, value) {
  const signature = JSON.stringify(value);
  if (drawn[key] === signature) return false;
  drawn[key] = signature;
  return true;
}

function toProblem(e) {
  if (e && typeof e === "object" && typeof e.message === "string" && "detail" in e) return e;
  return { code: "unknown", fix: "retry", message: "Something went wrong. Trying again often helps.", detail: String(e) };
}

async function copyText(text, status, fallback) {
  try {
    await navigator.clipboard.writeText(text);
    status.textContent = "Copied";
  } catch {
    window.getSelection().selectAllChildren(fallback);
    status.textContent = "Selected. Press Command C to copy.";
  }
  setTimeout(() => (status.textContent = ""), 4000);
}

function problemBox(id, problem) {
  const box = $(id);
  box.hidden = !problem;
  if (!changed(id, problem) || !problem) return;
  const technical = el("details", "technical");
  const pre = el("pre", "", problem.detail);
  pre.tabIndex = 0;
  const status = el("span", "hint");
  status.setAttribute("role", "status");
  const row = el("div", "copy-row");
  row.append(button("Copy details", "", () => copyText(problem.detail, status, pre)), status);
  technical.append(el("summary", "", "Details"), pre, row);
  box.replaceChildren(el("p", "", problem.message), technical);
}

function heroKind() {
  return report ? pickKind(report) : "vm";
}

function model() {
  const kind = heroKind();
  return { report, now: Date.now(), busy: busy.get(kind), failure: failures.get(kind), conflict, confirmDisk, confirmRecreate, fixTried, opening };
}

function renderFacts(facts) {
  $("home-facts").hidden = facts.length === 0;
  if (!changed("facts", facts)) return;
  $("home-facts").replaceChildren(
    ...facts.map(([term, text]) => {
      const row = el("div");
      row.append(el("dt", "", term), el("dd", "", text));
      return row;
    }),
  );
}

function renderSteps(steps) {
  $("home-steps").hidden = steps.length === 0;
  if (!changed("steps", steps)) return;
  const words = { done: "Done", current: "In progress", todo: "Waiting" };
  $("home-steps").replaceChildren(
    ...steps.map((s) => {
      const li = el("li", s.state);
      if (s.state === "current") li.setAttribute("aria-current", "step");
      li.append(el("span", "mark"), el("span", "label", s.label), el("span", "visually-hidden", `, ${words[s.state]}`));
      return li;
    }),
  );
}

function renderProgress(card) {
  const p = card.progress;
  $("home-progress").hidden = !p;
  if (!p) return;
  const measured = p.done != null && Boolean(p.total);
  $("home-meter").hidden = !measured;
  $("home-bar").hidden = measured;
  if (measured) {
    $("home-meter").max = p.total;
    $("home-meter").value = p.done;
  }
  setText("home-amount", p.text);
  setText("home-elapsed", card.elapsed);
}

function renderActions(card) {
  const wanted = [card.primary && { ...card.primary, cls: "primary" }, ...card.secondary.map((a) => ({ ...a, cls: a.action === "stop" || a.action === "dismiss" ? "quiet" : "" }))].filter(Boolean);
  if (!changed("actions", wanted)) return;
  const box = $("home-actions");
  const hadFocus = box.contains(document.activeElement);
  box.replaceChildren(
    ...wanted.map((a) => {
      const b = button(a.label, a.cls, () => perform(a.action));
      b.disabled = !a.action;
      return b;
    }),
  );
  if (hadFocus) (box.querySelector("button.primary:enabled") || $("home-title")).focus();
}

function renderGuide(current) {
  $("guide").hidden = current === null;
  if (current === null || !changed("guide", current)) return;
  $("guide-steps").replaceChildren(
    ...GUIDE.map((g, i) => {
      const li = el("li", i < current ? "done" : i === current ? "current" : "");
      if (i === current) li.setAttribute("aria-current", "step");
      const text = el("div");
      text.append(el("h3", "", g.title), el("p", "hint", g.text));
      li.append(el("span", "number", i < current ? "✓" : String(i + 1)), text);
      return li;
    }),
  );
}

function renderHome() {
  const card = home(model());
  $("home").dataset.tone = card.tone;
  $("home-dot").className = `dot ${card.tone}`;
  $("home-status").className = `pill ${card.tone}`;
  setText("home-status", card.status);
  setText("home-title", card.title);
  setText("home-body", card.body);
  renderFacts(card.facts);
  const warning = [card.warning, note?.message].filter(Boolean).join(" ");
  setText("home-warning", warning);
  $("home-warning").hidden = !warning;
  renderSteps(card.steps);
  renderProgress(card);
  renderActions(card);
  const technical = [card.details, note?.detail].filter(Boolean).join("\n");
  $("home-details").hidden = !technical;
  setText("home-technical", technical);
  renderGuide(card.guide);
  if (changed("announce", card.key)) {
    const step = card.steps.find((s) => s.state === "current");
    setText("announce", [card.status, card.title, step?.label].filter(Boolean).join(". "));
  }
}

function renderAddresses() {
  const state = report?.vm.state;
  const shown = Boolean(state) && !["unavailable", "busy"].includes(state);
  $("addresses").hidden = !shown;
  if (!shown) return;
  setText("change-ports", state === "not_set_up" ? "Choose ports before setting up" : "Change ports");
  $("change-ports").disabled = busy.has("vm");
  $("reveal").hidden = !(state === "running" && report.vm_account_file);
}

function dockerText(d) {
  let text = "Off.";
  if (d.enabled && d.active) text = `On now, isolation reduced. Socket: ${d.host_path}. Run levelrail-cli vm docker-context to set up the docker command.`;
  else if (d.enabled) text = "Turns on at the next start.";
  else if (d.active) text = "Still on. Restart Levelrail to turn it off.";
  const x = d.last_recheck;
  if (x?.result === "fail") text += ` The last isolation check failed (${x.detail}) and Levelrail was stopped.`;
  if (d.recheck_stale) text += " No recent isolation check, restart Levelrail.";
  return text;
}

function renderDocker() {
  const d = report?.docker;
  $("docker-access").hidden = !d;
  if (!d) return;
  $("docker-toggle").checked = d.enabled;
  const held = busy.has("vm") || report.vm.state === "busy";
  $("docker-toggle").disabled = held || !$("docker-confirm").hidden;
  setText("docker-summary", d.active ? "On" : d.enabled ? "On at next start" : "Off");
  $("docker-summary").className = `pill ${d.active || d.enabled ? "warn" : ""}`;
  setText("docker-state", dockerText(d));
  $("docker-restart").hidden = !(report.vm.state === "running" && (d.enabled !== d.active || d.recheck_stale));
  $("docker-restart").disabled = held;
}

function devActions(state) {
  const start = (label) => button(label, "", () => startRuntime("dev"));
  const ports = button("Ports", "quiet", () => changePorts("dev"));
  if (state === "running") {
    return [
      button("Open", "", () => openLocal("dev")),
      button("Sign-in file", "quiet", () => reveal("dev")),
      ports,
      button("Stop", "quiet", () => stop("dev")),
    ];
  }
  if (state === "stopped") return [start("Start"), ports];
  return state === "not_set_up" ? [start("Set up")] : [];
}

function renderDev() {
  const s = report?.dev;
  const working = busy.get("dev");
  setText("dev-status", working ? "Working" : s ? LABELS[s.state] : "Checking");
  $("dev-status").className = `pill ${working ? "busy" : { running: "good", error: "bad" }[s?.state] || ""}`;
  const text = working ? `Working. ${elapsed(Date.now() - working.since)}` : s?.url ? `${DEV_ABOUT} Address: ${s.url}` : DEV_ABOUT;
  setText("dev-detail", text);
  const state = working ? null : s?.state;
  if (changed("dev", state)) $("dev-actions").replaceChildren(...devActions(state));
  const failure = failures.get("dev")?.problem || (s?.state === "error" ? report.dev_problem : null);
  problemBox("dev-problem", failure || null);
}

function renderFound() {
  const checks = report?.welcome?.checks;
  $("found").hidden = !checks;
  if (!checks || !changed("found", checks)) return;
  $("found-checks").replaceChildren(
    ...checks.map((c) => {
      const li = el("li");
      const info = el("div", "info");
      info.append(el("div", "name", c.label), el("div", "detail", c.detail));
      li.append(el("span", `dot ${c.ok ? "good" : ""}`), info);
      return li;
    }),
  );
}

function render() {
  renderHome();
  renderAddresses();
  renderDocker();
  renderDev();
  renderFound();
}

function loadLocal() {
  loading ||= (async () => {
    $("refresh").textContent = "Checking";
    try {
      report = await invoke("local_status");
      if (failures.get("vm")?.action === "check") failures.delete("vm");
      if (report.vm.state === "running") fixTried = false;
      if (report.vm.state !== "stopped") conflict = null;
      // Whatever failed or was about to be asked is moot while something else is at work.
      if (report.vm.state === "busy") {
        failures.delete("vm");
        confirmDisk = false;
        confirmRecreate = false;
        note = null;
        if (panel?.kind === "vm") closePorts();
      }
    } catch (e) {
      failures.set("vm", { action: "check", problem: toProblem(e) });
    }
    loadedAt = Date.now();
    loading = null;
    $("refresh").textContent = "Check again";
    render();
  })();
  return loading;
}

// Runs one action on a runtime, keeps its failure and reloads what is true afterwards.
async function attempt(kind, name, working, fn) {
  if (busy.has(kind)) return;
  failures.delete(kind);
  note = null;
  conflict = null;
  confirmDisk = false;
  confirmRecreate = false;
  busy.set(kind, { ...working, since: Date.now() });
  render();
  let failure = null;
  try {
    await fn(busy.get(kind));
  } catch (e) {
    failure = { action: name, problem: toProblem(e) };
  }
  if (loading) await loading;
  await loadLocal();
  busy.delete(kind);
  // A slow start can fail here and still come up, which is not worth reporting.
  const recovered = ["setup", "helper", "start", "fix"].includes(name) && ["running", "busy"].includes(report?.[kind].state);
  if (failure && !recovered) failures.set(kind, failure);
  render();
  // A panel opened during the action had its buttons held back until now.
  if (panel) renderPortButtons();
}

const needsChoice = (found) => found?.roles.some((r) => r.recommended !== r.requested);
const usable = (found) => found.roles.every((r) => r.recommended > 0);
const PORT_KEYS = { dashboard: "dashboard", app_http: "http", app_https: "https" };
const recommended = (found) => Object.fromEntries(found.roles.map((r) => [PORT_KEYS[r.role], r.recommended || r.requested]));

// A first set up with a taken port uses the free one the CLI recommends; nothing depends on it yet.
function setUp(chosen) {
  const helper = Boolean(report?.lima);
  return attempt("vm", "setup", { kind: "setup", helper, phase: helper ? "helper" : "vm" }, async (b) => {
    if (helper) {
      await invoke("local_install_lima");
      report = await invoke("local_status");
      // A Mac that already has Levelrail only needed the helper back.
      if (report.vm.state !== "not_set_up") return;
      b.phase = "vm";
      b.progress = null;
    }
    let ports = chosen;
    if (!ports) {
      const found = await invoke("local_ports", { kind: "vm" });
      if (!usable(found)) return openPorts("vm", "setup", found);
      ports = recommended(found);
    }
    await invoke("local_setup", { ports });
  });
}

function recreate() {
  return attempt("vm", "setup", { kind: "setup", helper: false, phase: "vm" }, () => invoke("local_recreate_vm"));
}

// A saved port that is now taken is explained before anything starts.
function startRuntime(kind) {
  const finishing = kind === "vm" && Boolean(report?.vm_setup);
  return attempt(kind, "start", { kind: "start", finishing }, async () => {
    const found = await invoke("local_ports", { kind }).catch(() => null);
    if (found && kind === "dev" && (needsChoice(found) || !found.exists)) return openPorts(kind, found.exists ? "fix" : "first", found);
    if (found && needsChoice(found)) {
      if (!usable(found)) return openPorts(kind, "fix", found);
      conflict = found;
      return;
    }
    await invoke("local_start", { kind });
  });
}

function useFreePorts() {
  const found = conflict;
  if (!found) return;
  return attempt("vm", "start", { kind: "start" }, async () => {
    await invoke("local_set_ports", { kind: "vm", ports: recommended(found), confirmed: false });
    await invoke("local_start", { kind: "vm" });
  });
}

async function restart() {
  let blocked = null;
  await attempt("vm", "fix", { kind: "fix", step: 0 }, async (b) => {
    await invoke("local_stop", { kind: "vm" });
    b.step = 1;
    render();
    const found = await invoke("local_ports", { kind: "vm" }).catch(() => null);
    if (found && needsChoice(found) && usable(found)) {
      blocked = found;
      return;
    }
    await invoke("local_start", { kind: "vm" });
    b.step = 2;
    render();
  });
  fixTried = !["running", "busy"].includes(report?.vm.state);
  if (blocked && !failures.has("vm")) conflict = blocked;
  render();
}

function stop(kind) {
  fixTried = false;
  return attempt(kind, "stop", { kind: "stop" }, () => invoke("local_stop", { kind }));
}

async function openLocal(kind) {
  if (opening) return;
  opening = true;
  note = null;
  failures.delete(kind);
  render();
  try {
    note = await invoke("local_open", { kind });
    if (typeof note === "string") note = toProblem(note);
  } catch (e) {
    failures.set(kind, { action: "open", problem: toProblem(e) });
    await loadLocal();
  }
  opening = false;
  render();
}

async function reveal(kind) {
  try {
    await invoke("local_reveal_credentials", { kind });
    note = null;
  } catch (e) {
    note = toProblem(e);
  }
  render();
}

function checkAgain() {
  failures.clear();
  conflict = null;
  confirmDisk = false;
  confirmRecreate = false;
  note = null;
  render();
  invoke("refresh_all").then(renderProfiles, showServerProblem);
  return loadLocal();
}

function perform(name) {
  const kind = heroKind();
  const actions = {
    check: checkAgain,
    setup: () => {
      if (report?.disk_warning && !confirmDisk && !failures.has("vm")) {
        confirmDisk = true;
        return render();
      }
      return setUp();
    },
    helper: () => setUp(),
    recreate_ask: () => {
      confirmRecreate = true;
      render();
    },
    recreate,
    start: () => startRuntime(kind),
    use_free: useFreePorts,
    fix: restart,
    stop: () => stop(kind),
    open: () => openLocal(kind),
    reveal: () => reveal(kind),
    connect: () => {
      $("connect").open = true;
      $("url").focus();
    },
    ports: () => (conflict ? openPorts("vm", "fix", conflict) : changePorts("vm")),
    dismiss: () => {
      failures.delete(kind);
      conflict = null;
      confirmDisk = false;
      confirmRecreate = false;
      note = null;
      render();
    },
  };
  return actions[name]?.();
}

const PORT_STATES = { free: "free", in_use: "in use", denied: "not allowed", too_low: "too low", yours: "held by this instance" };
const PORT_MODES = {
  setup: { heading: "Choose ports, then set up", apply: "Set up" },
  first: { heading: "Choose ports, then start", apply: "Start" },
  fix: { heading: "A saved port is taken", apply: "Save and start" },
  change: { heading: "Change ports", apply: "Save" },
};

function openPorts(kind, mode, found) {
  panel = { kind, mode, found, values: recommended(found), confirming: false, checking: false };
  conflict = null;
  failures.delete(kind);
  $("advanced").open = true;
  render();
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
  li.append(el("span", `dot ${["free", "yours"].includes(r.state) ? "good" : "bad"}`), info, input);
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
  $("ports").hidden = !panel;
  if (!panel) return;
  $("ports-heading").textContent = `${panel.kind === "dev" ? "Developer mode" : "This Mac"}: ${PORT_MODES[panel.mode].heading}`;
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
    return !needsChoice(found);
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
  fixTried = false;
  if (mode === "setup") return setUp(values);
  if (mode === "first" && kind === "dev") return attempt(kind, "start", { kind: "start" }, () => invoke("local_start", { kind, ports: values }));
  return attempt(kind, mode === "change" ? "ports" : "start", { kind: confirmed ? "ports" : "start" }, async () => {
    const message = await invoke("local_set_ports", { kind, ports: values, confirmed });
    if (mode !== "change") return invoke("local_start", { kind });
    $("notice").textContent = message;
    $("notice").hidden = false;
  });
}

function advanced(fn) {
  problemBox("adv-problem", null);
  $("notice").hidden = true;
  return Promise.resolve()
    .then(fn)
    .catch((e) => problemBox("adv-problem", toProblem(e)));
}

function changePorts(kind) {
  return advanced(async () => openPorts(kind, "change", await invoke("local_ports", { kind }))).then(() => ($("advanced").open = true));
}

function setDockerAccess(enabled) {
  $("docker-confirm").hidden = true;
  $("docker-toggle").disabled = true;
  return advanced(() => invoke("local_set_docker_socket", { enabled })).then(loadLocal).then(render);
}

const SERVER_STATES = { online: ["good", "Online"], offline: ["bad", "Offline"], unknown: ["", "Checking"] };

function showServerProblem(e) {
  $("connect").open = true;
  problemBox("server-problem", toProblem(e));
}

function serverAction(fn) {
  problemBox("server-problem", null);
  return fn().catch(showServerProblem);
}

function renderProfiles(next) {
  profiles = next;
  $("servers").hidden = profiles.length === 0;
  setText("connect-title", profiles.length ? "Add another server" : "Connect to a server somewhere else");
  if (!changed("profiles", profiles)) return;
  const focused = document.activeElement?.dataset?.key;
  $("profiles").replaceChildren(
    ...profiles.map((p) => {
      const [tone, label] = SERVER_STATES[p.status] || SERVER_STATES.unknown;
      const li = el("li");
      const info = el("div", "info");
      const name = el("div", "name", p.name);
      name.append(el("span", `pill ${tone}`, label));
      info.append(name);
      if (p.name !== p.origin) info.append(el("div", "detail", p.origin));
      const open = button("Open", "", () => serverAction(() => invoke("open_dashboard", { id: p.id })));
      const remove = button("Remove", "quiet", () => serverAction(() => invoke("remove_profile", { id: p.id }).then(renderProfiles)));
      open.setAttribute("aria-label", `Open ${p.name}`);
      remove.setAttribute("aria-label", `Remove ${p.name}`);
      open.dataset.key = `open:${p.id}`;
      remove.dataset.key = `remove:${p.id}`;
      const bar = el("div", "actions");
      bar.append(open, remove);
      li.append(el("span", `dot ${tone}`), info, bar);
      return li;
    }),
  );
  if (focused) $("profiles").querySelector(`[data-key="${CSS.escape(focused)}"]`)?.focus();
}

// Keeps elapsed time and setup progress moving while something runs.
async function tick() {
  const vm = busy.get("vm");
  if (vm?.kind === "setup") {
    const next = await invoke("local_setup_progress").catch(() => undefined);
    if (busy.get("vm") !== vm) return;
    if (next) vm.progress = next;
    if (next === null && vm.adopted) {
      busy.delete("vm");
      return loadLocal();
    }
  }
  const elsewhere = !busy.size && report?.vm.state === "busy";
  if (elsewhere && Date.now() - loadedAt > BUSY_REFRESH_MS) loadLocal();
  if (busy.size || elsewhere) {
    renderHome();
    if (busy.has("dev")) renderDev();
  }
}

// A reload of this window must not offer Set up while a set up is still running.
async function adoptRunningSetup() {
  const progress = await invoke("local_setup_progress").catch(() => null);
  if (progress && !busy.has("vm")) busy.set("vm", { kind: "setup", adopted: true, helper: progress.steps === 1, progress, since: Date.now() });
  render();
}

$("ports-form").addEventListener("submit", (ev) => {
  ev.preventDefault();
  advanced(applyPorts);
});
$("ports-check").addEventListener("click", () => advanced(checkPorts));
$("ports-cancel").addEventListener("click", closePorts);
$("change-ports").addEventListener("click", () => changePorts("vm"));
$("reveal").addEventListener("click", () => advanced(() => invoke("local_reveal_credentials", { kind: "vm" })));
$("refresh").addEventListener("click", checkAgain);
$("home-copy").addEventListener("click", () => copyText($("home-technical").textContent, $("home-copied"), $("home-technical")));

$("docker-toggle").addEventListener("change", (ev) => {
  if (!ev.target.checked) return setDockerAccess(false);
  // Turning it on is only done by the confirm button.
  ev.target.checked = false;
  $("docker-confirm").hidden = false;
  renderDocker();
  $("docker-no").focus();
});
$("docker-yes").addEventListener("click", () => setDockerAccess(true));
$("docker-no").addEventListener("click", () => {
  $("docker-confirm").hidden = true;
  renderDocker();
  $("docker-toggle").focus();
});
$("docker-restart").addEventListener("click", restart);

$("add").addEventListener("submit", (ev) => {
  ev.preventDefault();
  serverAction(async () => {
    renderProfiles(await invoke("add_profile", { name: $("name").value, url: $("url").value }));
    ev.target.reset();
  });
});

window.addEventListener("focus", () => {
  if (!busy.size && Date.now() - loadedAt > FOCUS_REFRESH_MS) loadLocal();
});

setInterval(tick, 1000);
render();
invoke("list_profiles").then(renderProfiles, showServerProblem);
adoptRunningSetup().then(loadLocal);
// Remote status is polled natively; this only repaints it. Failures here must not clear a user error.
setInterval(() => invoke("list_profiles").then(renderProfiles, () => {}), 5000);
