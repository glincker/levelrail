import type { Levelrail } from "./client.ts";
import { readDefaults } from "./defaults.ts";
import { LevelrailApiError, LevelrailNetworkError } from "./errors.ts";
import type { RequestOptions } from "./types.ts";

export interface DeployFailure {
  code?: string;
  cause?: string;
  failing_step?: string;
  suggested_fix?: string;
}

export interface Deploy {
  id: string;
  status?: string;
  outcome?: string;
  outcome_reason?: string;
  error?: string;
  failure?: DeployFailure;
}

export interface DeployLogLine {
  line: string;
  stream: string;
  at?: string;
}

export interface WaitForDeployOptions {
  signal?: AbortSignal;
  timeoutMs?: number;
  intervalMs?: number;
}

export interface FollowDeployLogOptions {
  signal?: AbortSignal;
  intervalMs?: number;
  /** How long a finished deploy's log must be silent before following ends. */
  quietMs?: number;
}

/** A deploy that finished without becoming healthy. */
export class DeployError extends Error {
  readonly app: string;
  readonly deploy: Deploy;
  readonly reason: string;
  readonly code: string;

  constructor(app: string, deploy: Deploy) {
    const reason = deploy.failure?.cause ?? deploy.outcome_reason ?? deploy.error ?? "";
    super(`deploy ${deploy.id} of "${app}": ${deploy.outcome}${reason ? `: ${reason}` : ""}`);
    this.name = "DeployError";
    this.app = app;
    this.deploy = deploy;
    this.reason = reason;
    this.code = deploy.failure?.code ?? "";
  }
}

/** A deploy still unfinished when the wait gave up. */
export class DeployTimeoutError extends Error {
  readonly app: string;
  readonly deploy: Deploy | undefined;

  constructor(app: string, deploy: Deploy | undefined, timeoutMs: number, lastError?: unknown) {
    super(`deploy of "${app}" still unfinished after ${timeoutMs}ms`, { cause: lastError });
    this.name = "DeployTimeoutError";
    this.app = app;
    this.deploy = deploy;
  }
}

/** How long a follow rides out failed reads in a row. */
const followErrorGraceMs = 120_000;

function isTransient(err: unknown): boolean {
  if (err instanceof LevelrailApiError) return [429, 502, 503, 504].includes(err.status);
  return err instanceof LevelrailNetworkError || (err instanceof Error && err.name === "TimeoutError");
}

const isDone = (d: Deploy): boolean => Boolean(d.outcome) && d.outcome !== "in_progress";

const deployPath = (app: string, id: string): string => `/api/v1/apps/${encodeURIComponent(app)}/deploys/${encodeURIComponent(id)}`;

const getDeploy = (client: Levelrail, app: string, id: string, opts: RequestOptions): Promise<Deploy> =>
  client.request<Deploy>({ method: "GET", path: deployPath(app, id) }, opts);

function pause(ms: number, signal: AbortSignal): Promise<void> {
  return new Promise((resolve) => {
    if (signal.aborted) return resolve();
    const done = () => {
      clearTimeout(t);
      signal.removeEventListener("abort", done);
      resolve();
    };
    const t = setTimeout(done, ms);
    signal.addEventListener("abort", done, { once: true });
  });
}

/** Resolves once the deploy is healthy. "latest" is resolved once to a concrete id. */
export async function waitForDeploy(client: Levelrail, app: string, deployId = "latest", options: WaitForDeployOptions = {}): Promise<Deploy> {
  const d = readDefaults();
  const timeoutMs = options.timeoutMs ?? d.deployTimeoutMs;
  const intervalMs = options.intervalMs ?? d.deployPollMs;
  const deadline = AbortSignal.timeout(timeoutMs);
  const signal = options.signal ? AbortSignal.any([options.signal, deadline]) : deadline;
  let last: Deploy | undefined;
  let readError: unknown;
  while (!signal.aborted) {
    let delayMs = intervalMs;
    try {
      last = await getDeploy(client, app, last?.id ?? deployId, { signal });
      readError = undefined;
      if (isDone(last)) {
        if (last.outcome !== "healthy") throw new DeployError(app, last);
        return last;
      }
    } catch (err) {
      if (signal.aborted) break;
      if (!isTransient(err)) throw err;
      readError = err;
      if (err instanceof LevelrailApiError) delayMs = Math.max(delayMs, err.retryAfterMs ?? 0);
    }
    await pause(delayMs, signal);
  }
  options.signal?.throwIfAborted();
  throw new DeployTimeoutError(app, last, timeoutMs, readError);
}

/** Yields log lines until the deploy is finished and its log is quiet; the server keeps the stream open. */
export async function* followDeployLog(client: Levelrail, app: string, deployId = "latest", options: FollowDeployLogOptions = {}): AsyncGenerator<DeployLogLine> {
  const d = readDefaults();
  const intervalMs = options.intervalMs ?? d.deployPollMs;
  const quietMs = options.quietMs ?? d.followQuietMs;
  const stop = new AbortController();
  const signal = options.signal ? AbortSignal.any([options.signal, stop.signal]) : stop.signal;
  const first = await getDeploy(client, app, deployId, { signal });
  let lastLine = Date.now();
  let failure: unknown;
  const watch = async () => {
    let done = isDone(first);
    let failingSince: number | undefined;
    while (!signal.aborted) {
      await pause(done ? Math.max(1, lastLine + quietMs - Date.now()) : intervalMs, signal);
      if (signal.aborted) return;
      if (done) {
        if (Date.now() - lastLine >= quietMs) stop.abort();
        continue;
      }
      try {
        done = isDone(await getDeploy(client, app, first.id, { signal }));
        failingSince = undefined;
        if (done) lastLine = Date.now();
      } catch (err) {
        failingSince ??= Date.now();
        if (!isTransient(err) || Date.now() - failingSince > followErrorGraceMs) throw err;
      }
    }
  };
  const watching = watch().catch((err: unknown) => {
    if (signal.aborted) return;
    failure = err;
    stop.abort();
  });
  try {
    for await (const ev of client.stream({ method: "GET", path: `${deployPath(app, first.id)}/logs` }, { signal })) {
      const data = ev.data as Partial<DeployLogLine> | null;
      if (ev.event !== "message" || typeof data?.line !== "string") continue;
      lastLine = Date.now();
      yield data as DeployLogLine;
    }
  } catch (err) {
    if (!stop.signal.aborted) throw err;
  } finally {
    stop.abort();
    await watching;
  }
  options.signal?.throwIfAborted();
  if (failure) throw failure;
}
