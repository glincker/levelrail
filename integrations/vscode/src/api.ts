// Talks only to the operator's own control plane; no third-party calls.
export interface AppRow {
  name: string;
}

export interface EnvEntry {
  key: string;
  value: string;
  type: string;
  masked?: boolean;
}

export interface DeployRow {
  id: string;
  image: string;
  status: string;
  started_at: string;
  error?: string;
  commit_sha?: string;
}

export interface RollbackTarget {
  deploy_id: string;
  image: string;
  live: boolean;
  commit_sha?: string;
}

export interface Preview {
  pr_number: number;
  branch: string;
  status: string;
  state?: string;
  domain?: string;
}

export interface Diagnosis {
  explanation: string;
  suggestion: string;
  confidence: string;
  matched_signals?: { source: string; excerpt: string }[];
}

interface ListShape {
  items?: AppRow[];
  apps?: AppRow[];
}

export class Api {
  constructor(
    private readonly baseUrl: string,
    private readonly token: string,
  ) {}

  private headers(): Record<string, string> {
    return { authorization: `Bearer ${this.token}`, "content-type": "application/json" };
  }

  private url(path: string): string {
    return `${this.baseUrl.replace(/\/+$/, "")}${path}`;
  }

  private async call<T>(what: string, path: string, method = "GET", body?: unknown): Promise<T> {
    const res = await fetch(this.url(path), {
      method,
      headers: this.headers(),
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (!res.ok) {
      const detail = (await res.json().catch(() => undefined)) as { error?: string } | undefined;
      throw new Error(`${what} failed: ${res.status}${detail?.error ? ` ${detail.error}` : ""}`);
    }
    return (await res.json()) as T;
  }

  private appPath(app: string, rest: string): string {
    return `/api/v1/apps/${encodeURIComponent(app)}${rest}`;
  }

  /** Sensitive values come back masked; this view never reveals them. */
  listEnv(app: string): Promise<EnvEntry[]> {
    return this.call("list env", this.appPath(app, "/env/export?format=json&values=masked"));
  }

  async changeEnv(app: string, set: Record<string, string>, unset: string[]): Promise<void> {
    await this.call("save env", this.appPath(app, "/env"), "PUT", { set, unset });
  }

  listDeploys(app: string): Promise<DeployRow[]> {
    return this.call("list deploys", this.appPath(app, "/deploys"));
  }

  async rollbackTargets(app: string): Promise<RollbackTarget[]> {
    const body = await this.call<{ targets: RollbackTarget[] }>("list rollback targets", this.appPath(app, "/rollback-targets"));
    return body.targets;
  }

  async rollback(app: string, deployId: string): Promise<void> {
    await this.call("rollback", this.appPath(app, `/deploys/${encodeURIComponent(deployId)}/rollback`), "POST", { confirm: true });
  }

  listPreviews(app: string): Promise<Preview[]> {
    return this.call("list previews", this.appPath(app, "/previews"));
  }

  diagnose(app: string, deployId: string): Promise<Diagnosis> {
    return this.call("diagnose", this.appPath(app, `/diagnose?deploy_id=${encodeURIComponent(deployId)}`));
  }

  dashboardUrl(app: string): string {
    return this.url(`/apps/${encodeURIComponent(app)}`);
  }

  async listApps(): Promise<AppRow[]> {
    const res = await fetch(this.url("/api/v1/apps"), { headers: this.headers() });
    if (!res.ok) throw new Error(`list apps failed: ${res.status}`);
    const body = (await res.json()) as AppRow[] | ListShape;
    if (Array.isArray(body)) return body;
    return body.items ?? body.apps ?? [];
  }

  async deploy(app: string, image: string): Promise<void> {
    const res = await fetch(this.url(`/api/v1/apps/${encodeURIComponent(app)}/deploys`), {
      method: "POST",
      headers: this.headers(),
      body: JSON.stringify({ image }),
    });
    if (!res.ok) throw new Error(`deploy failed: ${res.status}`);
  }

  /** Streams SSE data lines of one deploy's log to onLine until the server closes. */
  async tailDeployLog(app: string, deployId: string, onLine: (line: string) => void, signal: AbortSignal): Promise<void> {
    const path = `/api/v1/apps/${encodeURIComponent(app)}/deploys/${encodeURIComponent(deployId)}/logs`;
    const res = await fetch(this.url(path), { headers: { ...this.headers(), accept: "text/event-stream" }, signal });
    if (!res.ok || !res.body) throw new Error(`log stream failed: ${res.status}`);
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buf = "";
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buf += decoder.decode(value, { stream: true });
      const lines = buf.split("\n");
      buf = lines.pop() ?? "";
      for (const l of lines) if (l.startsWith("data:")) onLine(l.slice(5).trimStart());
    }
  }
}
