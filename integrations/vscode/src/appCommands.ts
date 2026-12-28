import * as vscode from "vscode";
import { Api, AppRow, EnvEntry } from "./api";

type ApiFor = () => Promise<Api | undefined>;

export function registerAppCommands(ctx: vscode.ExtensionContext, apiFor: ApiFor): void {
  // Every command takes the clicked row, or asks for an app name from the palette.
  const command = (id: string, run: (api: Api, app: string) => Promise<void>) =>
    vscode.commands.registerCommand(id, async (row?: AppRow) => {
      const api = await apiFor();
      if (!api) return;
      try {
        const app = row?.name ?? (await pickApp(api));
        if (app) await run(api, app);
      } catch (err) {
        void vscode.window.showErrorMessage(err instanceof Error ? err.message : String(err));
      }
    });

  ctx.subscriptions.push(
    command("levelrail.env", editEnv),
    command("levelrail.rollback", rollback),
    command("levelrail.previews", previews),
    command("levelrail.failedDeploy", failedDeploy),
    command("levelrail.openDashboard", async (api, app) => {
      await vscode.env.openExternal(vscode.Uri.parse(api.dashboardUrl(app)));
    }),
  );
}

async function pickApp(api: Api): Promise<string | undefined> {
  const apps = await api.listApps();
  return vscode.window.showQuickPick(apps.map((a) => a.name), { placeHolder: "App" });
}

async function editEnv(api: Api, app: string): Promise<void> {
  const entries = await api.listEnv(app);
  const items: (vscode.QuickPickItem & { entry?: EnvEntry })[] = [
    { label: "Add a variable" },
    ...entries.map((entry) => ({
      label: entry.key,
      description: entry.masked ? "masked" : entry.value,
      detail: entry.type,
      entry,
    })),
  ];
  const picked = await vscode.window.showQuickPick(items, { placeHolder: `Environment of ${app}` });
  if (!picked) return;
  const entry = picked.entry;
  if (!entry) {
    const key = await vscode.window.showInputBox({ prompt: "Variable name" });
    if (key) await setValue(api, app, key, "", false);
    return;
  }
  const action = await vscode.window.showQuickPick(["Change value", "Remove"], { placeHolder: entry.key });
  if (action === "Change value") await setValue(api, app, entry.key, entry.masked ? "" : entry.value, !!entry.masked);
  if (action !== "Remove") return;
  if (!(await confirm(`Remove ${entry.key} from ${app}?`, "Remove"))) return;
  await api.changeEnv(app, {}, [entry.key]);
  void vscode.window.showInformationMessage(`Removed ${entry.key}.`);
}

async function setValue(api: Api, app: string, key: string, current: string, secret: boolean): Promise<void> {
  const value = await vscode.window.showInputBox({ prompt: `New value of ${key}`, value: current, password: secret });
  // An empty entry over a masked value would wipe it by accident.
  if (value === undefined || (secret && value === "")) return;
  await api.changeEnv(app, { [key]: value }, []);
  void vscode.window.showInformationMessage(`Saved ${key}.`);
}

async function rollback(api: Api, app: string): Promise<void> {
  const targets = (await api.rollbackTargets(app)).filter((t) => !t.live);
  if (targets.length === 0) {
    void vscode.window.showInformationMessage(`${app} has no earlier release to roll back to.`);
    return;
  }
  const picked = await vscode.window.showQuickPick(
    targets.map((t) => ({ label: t.image, description: t.commit_sha?.slice(0, 7), id: t.deploy_id })),
    { placeHolder: `Roll ${app} back to` },
  );
  if (!picked || !(await confirm(`Roll ${app} back to ${picked.label}?`, "Roll back"))) return;
  await api.rollback(app, picked.id);
  void vscode.window.showInformationMessage(`Rollback of ${app} started.`);
}

async function previews(api: Api, app: string): Promise<void> {
  const list = await api.listPreviews(app);
  if (list.length === 0) {
    void vscode.window.showInformationMessage(`${app} has no previews.`);
    return;
  }
  const picked = await vscode.window.showQuickPick(
    list.map((p) => ({
      label: `#${p.pr_number} ${p.branch}`,
      description: p.state || p.status,
      detail: p.domain,
    })),
    { placeHolder: `Previews of ${app} (pick one to open it)` },
  );
  if (picked?.detail) await vscode.env.openExternal(vscode.Uri.parse(`https://${picked.detail}`));
}

async function failedDeploy(api: Api, app: string): Promise<void> {
  const failed = (await api.listDeploys(app)).find((d) => d.status === "failed");
  if (!failed) {
    void vscode.window.showInformationMessage(`${app} has no failed deploy.`);
    return;
  }
  const why = await api.diagnose(app, failed.id);
  const signals = (why.matched_signals ?? []).map((s) => `- ${s.source}: ${s.excerpt}`);
  const content = [
    `# Failed deploy of ${app}`,
    `Deploy ${failed.id}, image ${failed.image}, started ${failed.started_at}.`,
    "## Error",
    failed.error || "No error message was recorded.",
    "## Likely cause",
    why.explanation,
    why.suggestion,
    ...(signals.length ? ["## Evidence", ...signals] : []),
    `Open in the dashboard: ${api.dashboardUrl(app)}/deploys`,
  ].join("\n\n");
  const doc = await vscode.workspace.openTextDocument({ content, language: "markdown" });
  await vscode.window.showTextDocument(doc, { preview: true });
}

async function confirm(question: string, yes: string): Promise<boolean> {
  return (await vscode.window.showWarningMessage(question, { modal: true }, yes)) === yes;
}
