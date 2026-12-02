const invoke = window.__TAURI__.core.invoke;
const list = document.getElementById("profiles");
const empty = document.getElementById("empty");
const errorBox = document.getElementById("error");

function render(profiles) {
  list.replaceChildren();
  empty.hidden = profiles.length > 0;
  for (const p of profiles) {
    const li = document.createElement("li");
    const dot = document.createElement("span");
    dot.className = "dot " + p.status;
    dot.title = p.status;
    const info = document.createElement("div");
    info.className = "info";
    const name = document.createElement("div");
    name.className = "name";
    name.textContent = p.name + " (" + p.status + ")";
    const origin = document.createElement("div");
    origin.className = "origin";
    origin.textContent = p.origin;
    info.append(name, origin);
    const open = document.createElement("button");
    open.type = "button";
    open.textContent = "Open";
    open.addEventListener("click", () => run(() => invoke("open_dashboard", { id: p.id })));
    const del = document.createElement("button");
    del.type = "button";
    del.textContent = "Remove";
    del.addEventListener("click", () => run(() => invoke("remove_profile", { id: p.id }).then(render)));
    li.append(dot, info, open, del);
    list.append(li);
  }
}

async function run(fn) {
  errorBox.textContent = "";
  try {
    await fn();
  } catch (e) {
    errorBox.textContent = String(e);
  }
}

document.getElementById("refresh").addEventListener("click", () => run(() => invoke("refresh_all").then(render)));
document.getElementById("add").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const name = document.getElementById("name").value;
  const url = document.getElementById("url").value;
  run(async () => {
    render(await invoke("add_profile", { name, url }));
    ev.target.reset();
  });
});

run(() => invoke("list_profiles").then(render));
