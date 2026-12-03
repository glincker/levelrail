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

function localActions(kind, state) {
  const open = button("Open", "primary", () => run(() => invoke("local_open", { kind })));
  const signIn = button("Sign-in file", "quiet", () => run(() => invoke("local_reveal_credentials", { kind })));
  const stop = button("Stop", "", () => act(kind, { title: "Stopping", detail: "Shutting down cleanly." }, "local_stop"));
  if (state === "running") return [open, signIn, stop];
  if (state === "stopped") return [button("Start", "primary", () => act(kind, { title: "Starting", detail: "This can take a minute." }, "local_start"))];
  if (state === "not_set_up") return [button("Set up", "primary", () => act(kind, { title: "Setting up", detail: "Downloading and creating the VM. This takes several minutes." }, "local_setup"))];
  if (state === "error" && kind === "vm") return [stop];
  return [];
}

function renderLocal() {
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
      const extra = working ? (working.progress ? setupText(working.progress) : working.detail) : s.url || s.detail || about;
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
  await run(async () => {
    report = await invoke("local_status");
  });
  loading = false;
  renderLocal();
}

function renderProfiles(profiles) {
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
  run(() => invoke("refresh_all").then(renderProfiles));
  loadLocal();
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
