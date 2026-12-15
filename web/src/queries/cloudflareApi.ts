import { ApiError } from '../lib/apiError'
import { recordCfRead } from './cloudflareFreshness'

// Cloudflare hub routes answer {error:code, message}; 404 and 501 keep the older {error:"text"} body.
export class CfApiError extends ApiError {
  readonly line?: number
  readonly hostname?: string
  readonly recordId?: string
  readonly action?: string
  readonly installed?: { app: string; domain: string }[]
  readonly missing?: string[]
  readonly batchesDone?: number
  readonly batches?: number
  readonly retryAfterSec?: number

  constructor(
    status: number,
    message: string,
    code: string,
    extra: {
      line?: number
      hostname?: string
      recordId?: string
      action?: string
      installed?: { app: string; domain: string }[]
      missing?: string[]
      batchesDone?: number
      batches?: number
      retryAfterSec?: number
    } = {},
  ) {
    super(status, message, { code })
    this.line = extra.line
    this.hostname = extra.hostname
    this.recordId = extra.recordId
    this.action = extra.action
    this.installed = extra.installed
    this.missing = extra.missing
    this.batchesDone = extra.batchesDone
    this.batches = extra.batches
    this.retryAfterSec = extra.retryAfterSec
  }
}

const CODE_SHAPE = /^[a-z][a-z0-9_]*$/

// A body of only {error:"sync_too_soon"} still names its code.
function bareCode(error: string | undefined): string {
  return error && CODE_SHAPE.test(error) ? error : ''
}

function retryAfter(res: Response): number | undefined {
  const n = Number(res.headers.get('Retry-After'))
  return res.status === 429 && Number.isFinite(n) && n > 0 ? n : undefined
}

export async function readCfError(
  res: Response,
  fallback: string,
): Promise<CfApiError> {
  const body = (await res.json().catch(() => null)) as {
    error?: string
    message?: string
    code?: string
    line?: number
    hostname?: string
    record_id?: string
    action?: string
    installed?: { app: string; domain: string }[]
    missing?: string[]
    batches_done?: number
    batches?: number
  } | null
  const isCode =
    body?.error !== undefined &&
    body.message !== undefined &&
    CODE_SHAPE.test(body.error)
  return new CfApiError(
    res.status,
    (isCode ? body.message : (body?.message ?? body?.error)) ??
      `${fallback}: ${res.status}`,
    body?.code ?? (isCode ? (body.error ?? '') : bareCode(body?.error)),
    {
      retryAfterSec: retryAfter(res),
      line: typeof body?.line === 'number' ? body.line : undefined,
      hostname: body?.hostname,
      recordId: body?.record_id,
      action: body?.action,
      installed: Array.isArray(body?.installed) ? body.installed : undefined,
      missing: Array.isArray(body?.missing) ? body.missing : undefined,
      batchesDone:
        typeof body?.batches_done === 'number' ? body.batches_done : undefined,
      batches: typeof body?.batches === 'number' ? body.batches : undefined,
    },
  )
}

export interface CfRequestOptions {
  method?: string
  body?: unknown
  signal?: AbortSignal
  fallbackMessage: string
}

export async function cfRequest<T>(
  path: string,
  { method, body, signal, fallbackMessage }: CfRequestOptions,
): Promise<T> {
  const hasBody = body !== undefined
  const res = await fetch(path, {
    method,
    headers: hasBody ? { 'Content-Type': 'application/json' } : undefined,
    body: hasBody ? JSON.stringify(body) : undefined,
    signal,
  })
  if (!res.ok) throw await readCfError(res, fallbackMessage)
  if (res.status === 204) return null as T
  const data = (await res.json()) as T
  if (!method || method === 'GET') recordCfRead(data, res.headers)
  return data
}

export function hasCode(e: unknown, code: string): boolean {
  return e instanceof ApiError && e.code === code
}

// Hide a tab body quietly when the feature is absent or not configured.
export function isCfUnavailable(e: unknown): boolean {
  return e instanceof ApiError && (e.status === 404 || e.status === 501)
}

// ref: 1098a2fdd973
