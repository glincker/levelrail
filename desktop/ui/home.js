// What the home card says for each state. Pure data, so it is tested without a window.
(function (root) {
  const SETUP_STEPS = ["Find the right version", "Download Levelrail", "Check that the download is genuine", "Prepare a private space and start Levelrail"];
  const HELPER_STEP = "Download a free helper tool";
  const FIX_STEPS = ["Stop Levelrail safely", "Start it again", "Check that it is safe to open"];
  const GUIDE = [
    { title: "Set up", text: "Levelrail is downloaded and set up on this Mac." },
    { title: "Create your account", text: "Choose a username and password. It stays on your own Levelrail." },
    { title: "Run your first app", text: "In the dashboard, pick a ready-made template or point Levelrail at your code. Apps on this Mac can only be opened on this Mac. To put one on the internet, use Levelrail on a server." },
  ];

  const megabytes = (n) => `${Math.round(n / 1048576)} MB`;

  function elapsed(ms) {
    const s = Math.max(0, Math.floor(ms / 1000));
    return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
  }

  function amount(p) {
    if (!p || p.done == null) return "";
    if (!p.total) return `${megabytes(p.done)} so far`;
    return `${megabytes(p.done)} of ${megabytes(p.total)} (${Math.min(100, Math.floor((p.done * 100) / p.total))}%)`;
  }

  function steps(labels, current) {
    return labels.map((label, i) => ({ label, state: i < current ? "done" : i === current ? "current" : "todo" }));
  }

  /** The card is about the built in runtime, unless only the developer one is in use. */
  function pickKind(report) {
    const idle = ["not_set_up", "unavailable"].includes(report.vm.state);
    return idle && report.dev.state === "running" ? "dev" : "vm";
  }

  function details(lines) {
    return lines.filter(Boolean).join("\n");
  }

  function view(card) {
    return { tone: "neutral", body: "", facts: [], warning: "", steps: [], progress: null, elapsed: "", primary: null, secondary: [], guide: null, details: "", ...card };
  }

  const action = (label, name) => ({ label, action: name });
  const STOP = action("Stop", "stop");
  const BACK = action("Go back", "dismiss");

  function setupView(m) {
    const b = m.busy;
    const p = b.progress;
    const labels = b.helper ? [HELPER_STEP, ...SETUP_STEPS] : SETUP_STEPS;
    const offset = b.helper ? 1 : 0;
    const inHelper = b.helper && (b.phase === "helper" || p?.steps === 1);
    const current = inHelper ? 0 : offset + Math.max(0, (p?.steps > 1 ? p.step : 1) - 1);
    return view({
      key: `setting_up:${current}`,
      tone: "busy",
      status: "Setting up",
      title: "Setting up Levelrail",
      body: "You can leave this window open and do something else. Keep your Mac awake and online.",
      steps: steps(labels, current),
      progress: { done: p?.done ?? null, total: p?.total ?? null, text: amount(p) },
      elapsed: b.adopted ? "" : `Time so far: ${elapsed(m.now - b.since)}`,
      guide: 0,
      details: details([p && `Current step: ${p.label}`, p?.activity && `Latest message: ${p.activity}`]),
    });
  }

  function workingView(m) {
    const b = m.busy;
    if (b.kind === "setup") return setupView(m);
    const base = { tone: "busy", progress: { done: null, total: null, text: "" }, elapsed: `Time so far: ${elapsed(m.now - b.since)}` };
    if (b.kind === "fix") {
      return view({ ...base, key: `fixing:${b.step || 0}`, status: "Restarting", title: "Restarting Levelrail", body: "This usually takes a minute or two.", steps: steps(FIX_STEPS, b.step || 0) });
    }
    if (b.kind === "stop") return view({ ...base, key: "stopping", status: "Stopping", title: "Stopping Levelrail", body: "Shutting down cleanly." });
    if (b.kind === "ports") return view({ ...base, key: "changing", status: "Restarting", title: "Applying your change", body: "Levelrail restarts and checks that the dashboard answers." });
    if (b.finishing) return view({ ...base, key: "finishing", status: "Setting up", title: "Finishing setup", body: "This can take a while. You can leave this window open. Keep your Mac awake and online." });
    return view({ ...base, key: "starting", status: "Starting", title: "Starting Levelrail", body: "This can take a minute or two." });
  }

  const ELSEWHERE = {
    init: ["Setting up", "Levelrail is being set up"],
    start: ["Starting", "Levelrail is starting"],
    stop: ["Stopping", "Levelrail is stopping"],
    ports: ["Restarting", "Levelrail is restarting"],
    recreate: ["Setting up", "Levelrail is being set up again"],
    upgrade: ["Updating", "Levelrail is being updated"],
    export: ["Backing up", "Levelrail is being backed up"],
    reset: ["Removing", "Levelrail is being reset"],
    uninstall: ["Removing", "Levelrail is being removed"],
  };

  // Work this window did not start. No button: anything offered here could interrupt it.
  function busyElsewhere(m) {
    const { operation, since } = m.report.vm;
    const [status, title] = ELSEWHERE[operation] || ["Busy", "Levelrail is busy"];
    const from = Date.parse(since || "");
    return view({
      key: `busy:${operation}`,
      tone: "busy",
      status,
      title,
      body: "This is still in progress. Leave it to finish, this card updates by itself. Keep your Mac awake.",
      progress: { done: null, total: null, text: "" },
      elapsed: Number.isNaN(from) ? "" : `Time so far: ${elapsed(m.now - from)}`,
      guide: operation === "init" ? 0 : null,
      details: details([`Operation in progress: ${operation}`, "Only if it is truly stuck, run `levelrail-cli vm stop --force` in Terminal. That makes the operation fail."]),
    });
  }

  function needsRestart(m, problem, tried) {
    return view({
      key: tried ? "restart_failed" : "needs_restart",
      tone: tried ? "bad" : "warn",
      status: tried ? "Still not ready" : "Needs a restart",
      title: tried ? "Restarting did not fix it" : "Levelrail needs a quick restart",
      body: tried ? `${problem.message} If it keeps happening, restart your Mac and open Levelrail again.` : problem.message,
      primary: tried ? action("Try again", "fix") : action("Fix it", "fix"),
      secondary: tried ? [action("Check again", "check"), action("Change the address", "ports"), STOP] : [STOP],
      details: problem.detail,
    });
  }

  const AGAIN = action("Set up again", "recreate_ask");

  function confirmRecreate() {
    return view({
      key: "recreate_confirm",
      tone: "warn",
      status: "Please confirm",
      title: "Start setup over?",
      body: "This deletes the unfinished copy of Levelrail and sets it up again from the start. It holds no apps or data yet.",
      primary: action("Delete it and set up again", "recreate"),
      secondary: [BACK],
    });
  }

  function unfinished(setup, detail) {
    if (setup.recreate_advised) {
      return view({ key: "setup_stuck", tone: "bad", status: "Setup stuck", title: "Setup has to start over", body: "Levelrail is only half set up and trying again has not finished it. It holds no apps or data yet.", primary: AGAIN, secondary: [action("Try once more", "start")], details: detail });
    }
    return view({ key: "setup_unfinished", tone: "warn", status: "Not finished", title: "Setup did not finish", body: "Finishing it carries on where it stopped. Keep your Mac awake and online.", primary: action("Finish setting up", "start"), secondary: [AGAIN], details: detail });
  }

  function failed(problem, retry, secondary) {
    if (problem.fix === "stop") {
      return view({ key: "unsafe", tone: "bad", status: "Action needed", title: "Stop Levelrail now", body: problem.message, primary: action("Stop now", "stop"), details: problem.detail });
    }
    return view({ key: `failed:${problem.code}`, tone: "bad", status: "Problem", title: retry.title, body: problem.message, primary: action(retry.label || "Try again", retry.action), secondary, details: problem.detail });
  }

  const FAILED_TITLES = { setup: "Setup did not finish", helper: "Setup did not finish", start: "Levelrail did not start", stop: "Levelrail did not stop", open: "Levelrail did not open", fix: "Restarting did not work", ports: "The change was not applied", check: "Could not check this Mac" };

  function failureView(m) {
    const { action: name, problem } = m.failure;
    if (name === "fix" && problem.fix !== "stop") return needsRestart(m, problem, true);
    if (problem.fix === "restart") return needsRestart(m, problem, false);
    if (problem.fix === "recreate") return unfinished({ recreate_advised: true }, problem.detail);
    // Once the VM exists, setting up again would only be refused; starting it finishes the job.
    const again = ["setup", "helper"].includes(name) ? (m.report?.vm_setup ? "start" : "setup") : name;
    return failed(problem, { title: FAILED_TITLES[name] || "Something went wrong", action: again }, name === "check" ? [] : [BACK]);
  }

  function conflictView() {
    return view({
      key: "conflict",
      tone: "warn",
      status: "Address in use",
      title: "Another app is using Levelrail's address",
      body: "Levelrail can use a free address instead. The other app is left alone. Bookmarks to the old address will need updating.",
      primary: action("Use a free address and start", "use_free"),
      secondary: [action("Let me choose", "ports"), BACK],
      details: "",
    });
  }

  function setupFacts(report) {
    const helper = report.lima ? ` This includes Lima ${report.lima.version}, a free helper tool (${megabytes(report.lima.bytes)}), checked before it is used.` : "";
    const free = report.free_gib == null ? "" : ` You have ${report.free_gib} GB free.`;
    return [
      ["What happens", "Levelrail gets its own private space on this Mac. It cannot see your files unless you share a folder."],
      ["Time", "Usually several minutes, longer on a slow connection."],
      ["Download", `Several hundred MB, one time.${helper}`],
      ["Disk space", `At least ${report.min_free_gib ?? 10} GB free is recommended.${free}`],
      ["Memory", "Uses up to about 3 GB while it is running."],
    ];
  }

  function notSetUp(m) {
    const r = m.report;
    const risky = Boolean(r.disk_warning);
    return view({
      key: m.confirmDisk ? "not_set_up:confirm" : "not_set_up",
      status: "Not set up yet",
      title: "Run your own apps on this Mac",
      body: "Levelrail runs apps on a computer you control and gives you one dashboard to manage them.",
      facts: setupFacts(r),
      warning: risky ? `Your disk is getting full (${r.free_gib} GB free). Setup may fail or fill it up.` : "",
      primary: action(m.confirmDisk ? "Set up anyway" : "Set up Levelrail on this Mac", "setup"),
      secondary: m.confirmDisk ? [BACK] : [],
      guide: 0,
      details: details([r.disk_warning, r.lima && `Download source: the Lima project's release, version ${r.lima.version}`]),
    });
  }

  function runningView(m, kind) {
    const r = m.report;
    const url = r[kind].url;
    const base = { tone: "good", secondary: [STOP], details: details([url && `Address: ${url}`, kind === "dev" && "Running in developer mode (see Advanced)."]) };
    const opening = m.opening ? action("Opening", null) : null;
    if (kind === "vm" && r.vm_needs_account === true) {
      return view({
        ...base,
        key: "no_account",
        status: "Running",
        title: "Create your account",
        body: "Levelrail is ready. It opens in a new window with a one-time setup code already filled in, and you choose the username and password.",
        primary: opening || action("Create your account", "open"),
        guide: 1,
      });
    }
    if (kind === "vm" && r.vm_account_file) {
      return view({
        ...base,
        key: "auto_account",
        status: "Running",
        title: "An account was made for you",
        body: "Levelrail created an administrator account automatically. Its sign-in details are saved in a file on this Mac. Open Levelrail and sign in with them.",
        primary: opening || action("Open Levelrail", "open"),
        secondary: [action("Show sign-in details", "reveal"), STOP],
      });
    }
    return view({
      ...base,
      key: "running",
      status: "Running",
      title: "Levelrail is running",
      body: "Open the dashboard to add and manage your apps. Only this Mac can reach it.",
      primary: opening || action("Open Levelrail", "open"),
    });
  }

  function unavailable(m) {
    const r = m.report;
    const problem = r.vm_problem || { code: "unknown", message: "Levelrail cannot run here right now.", fix: "retry", detail: r.vm.detail || "" };
    if (problem.code === "unsupported_mac") {
      return view({
        key: "unsupported",
        status: "Not available here",
        title: "Connect to Levelrail on a server",
        body: `${problem.message} You can still use this app with a Levelrail that runs on a server.`,
        primary: action("Connect to a server", "connect"),
        details: problem.detail,
      });
    }
    if (problem.code === "missing_helper" && r.lima) {
      // Nothing exists yet, so fetching the helper is simply the first part of setup.
      if (r.welcome) return notSetUp(m);
      return view({
        key: "helper_missing",
        tone: "warn",
        status: "Needs a download",
        title: "One part has to be downloaded again",
        body: `Your Levelrail is still on this Mac, but a helper tool it needs is missing. The download is ${megabytes(r.lima.bytes)} and is checked before it is used.`,
        primary: action("Download and continue", "helper"),
        details: details([problem.detail, `Lima ${r.lima.version}, from the Lima project's release.`]),
      });
    }
    const hint = problem.code === "missing_app_part"
      ? "Install the command line tool, then check again:\ncurl -fsSL https://raw.githubusercontent.com/glincker/levelrail/main/install-cli.sh | sh"
      : problem.code === "missing_helper" ? "Install Lima, then check again:\nbrew install lima" : "";
    const card = failed(problem, { title: hint ? "Something is missing" : "Levelrail cannot run right now", label: "Check again", action: "check" }, []);
    return { ...card, details: details([problem.detail, hint]) };
  }

  /** `m` is {report, now, busy, failure, conflict, confirmDisk, confirmRecreate, fixTried, opening}. */
  function home(m) {
    if (m.busy) return workingView(m);
    if (m.report?.vm.state === "busy") return busyElsewhere(m);
    if (m.confirmRecreate) return confirmRecreate();
    if (m.failure) return failureView(m);
    if (m.conflict) return conflictView();
    if (!m.report) return view({ key: "checking", status: "Checking", title: "Checking this Mac", body: "One moment.", progress: { done: null, total: null, text: "" } });
    const kind = pickKind(m.report);
    const runtime = m.report[kind];
    if (runtime.state === "running") return runningView(m, kind);
    if (runtime.state === "not_set_up") return notSetUp(m);
    if (runtime.state === "unavailable") return unavailable(m);
    if (runtime.state === "stopped" && kind === "vm" && m.report.vm_setup) return unfinished(m.report.vm_setup, "");
    if (runtime.state === "stopped") {
      return view({ key: "stopped", status: "Stopped", title: "Levelrail is stopped", body: "Your apps and data are kept. Start it to use them again.", primary: action("Start", "start") });
    }
    const problem = m.report.vm_problem || { code: "unknown", message: "Something went wrong.", fix: "retry", detail: runtime.detail || "" };
    if (problem.fix === "restart") return needsRestart(m, problem, Boolean(m.fixTried));
    return failed(problem, { title: "Levelrail has a problem", action: "check" }, [action("Restart Levelrail", "fix"), STOP]);
  }

  const api = { home, pickKind, megabytes, elapsed, GUIDE };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.LevelrailHome = api;
})(this);
