const invoke = window.__TAURI__.core.invoke;
const $ = (id) => document.getElementById(id);
const LOCAL = [
  { kind: "vm", title: "Private VM", about: "Runs apps in an isolated Linux VM. No Docker Desktop needed. Experimental." },
  { kind: "dev", title: "Developer mode", about: "Uses the Docker you already have. Needs a control plane binary." },
];
const LABELS = { running: "Running", stopped: "Stopped", not_set_up: "Not set up", unavailable: "Unavailable", error: "Problem" };
const busy = new Map();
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
  busy.set(kind, label);
  renderLocal();
  await run(() => invoke(command, { kind }));
  busy.delete(kind);
  await loadLocal();
}

function localActions(kind, state) {
  const open = button("Open", "primary", () => run(() => invoke("local_open", { kind })));
  const signIn = button("Sign-in file", "quiet", () => run(() => invoke("local_reveal_credentials", { kind })));
  const stop = button("Stop", "", () => act(kind, "Stopping", "local_stop"));
  if (state === "running") return [open, signIn, stop];
  if (state === "stopped") return [button("Start", "primary", () => act(kind, "Starting", "local_start"))];
  if (state === "not_set_up") return [button("Set up", "primary", () => act(kind, "Downloading and creating the VM, this takes several minutes", "local_setup"))];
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
      const status = working || LABELS[s.state];
      const extra = working ? "" : s.url || s.detail || about;
      const dot = working ? "busy" : { running: "online", error: "offline" }[s.state] || "unknown";
      return row(dot, title + " · " + status, extra, working ? [] : localActions(kind, s.state));
    }),
  );
}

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
