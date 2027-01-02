// Shared HTTP-error helpers for every fetcher under web/src/queries/*.ts.
// Centralizing this here means a 401 (no session, or one that expired
// mid-use) can be detected in exactly one place (isUnauthorized) instead
// of every fetcher re-implementing its own status check, and the app
// shell's global QueryCache/MutationCache handler (see main.tsx) can react
// to it uniformly: redirect to /login, distinct from how a 404/500 still
// renders in each route's own error boundary.

import { getDemoInfo } from './demoStore'

export interface ApiErrorFix {
  id: string
  label: string
  /** CLI command for the fix, when the server has one. */
  command?: string
}

/** One deploy policy rule that blocked a deploy. */
export interface ApiPolicyViolation {
  /** Set when one deploy covers several services. */
  service?: string
  code: string
  message: string
  next_action?: string
}

interface TypedDetails {
  code: string
  fix?: ApiErrorFix
  requestId?: string
  needs?: string
  capability?: string
  zones?: string[]
  retryAfterMs?: number
  environment?: string
  suggestedPort?: number
  violations?: ApiPolicyViolation[]
}

// readErrorMessage records typed bodies here, keyed by their message, so the
// ApiError every fetcher builds from that message carries code, fix and request id.
const typedDetails = new Map<string, TypedDetails>()
const MAX_TYPED_DETAILS = 50

// Only the borrowed backup key 409 may be forced. These 409s carry no own code,
// and others (live provisions are billed servers) must never offer force.
export function isBorrowedKeyConflict(err: unknown): boolean {
  return (
    err instanceof ApiError &&
    err.status === 409 &&
    err.message.startsWith('backup targets')
  )
}

export class ApiError extends Error {
  readonly status: number
  readonly code?: string
  readonly fix?: ApiErrorFix
  readonly requestId?: string
  readonly needs?: string
  readonly capability?: string
  readonly zones?: string[]
  readonly retryAfterMs?: number
  readonly environment?: string
  readonly suggestedPort?: number
  readonly violations?: ApiPolicyViolation[]

  constructor(status: number, message: string, details?: TypedDetails) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    const d = details ?? typedDetails.get(message)
    if (d) {
      this.code = d.code
      this.fix = d.fix
      this.requestId = d.requestId
      this.needs = d.needs
      this.capability = d.capability
      this.zones = d.zones
      this.retryAfterMs = d.retryAfterMs
      this.environment = d.environment
      this.suggestedPort = d.suggestedPort
      this.violations = d.violations
    }
  }
}

export function isUnauthorized(error: unknown): boolean {
  return error instanceof ApiError && error.status === 401
}

// Not allowed or switched off: cards that hide when empty stay hidden for these.
export function isHiddenLoadError(error: unknown): boolean {
  return (
    error instanceof ApiError && [401, 403, 404, 501].includes(error.status)
  )
}

// The demo gate's refusals never change on retry, so callers treat them as final.
export function isDemoFinalError(error: unknown): boolean {
  if (!(error instanceof ApiError)) return false
  if (error.status === 403) {
    return error.code === 'demo_readonly' || error.code === 'demo_disabled'
  }
  // The demo build leaves some subsystems unconfigured and answers 501; that never changes on retry.
  return error.status === 501 && getDemoInfo().enabled
}

// shouldRetryQuery keeps TanStack's 3 attempts except where a retry cannot change the answer.
export function shouldRetryQuery(
  failureCount: number,
  error: unknown,
): boolean {
  if (isUnauthorized(error)) return false
  return !isDemoFinalError(error) && failureCount < 3
}

const MAX_RETRY_DELAY_MS = 30_000

// retryDelayForQuery waits as long as a 429 Retry-After asks, else TanStack's usual backoff.
export function retryDelayForQuery(attempt: number, error: unknown): number {
  if (error instanceof ApiError && error.retryAfterMs) {
    return Math.min(error.retryAfterMs, MAX_RETRY_DELAY_MS)
  }
  return Math.min(1000 * 2 ** attempt, MAX_RETRY_DELAY_MS)
}

// TanStack Router's own errorComponent props type error as unknown, not
// Error, since a thrown value is never actually guaranteed to be one.
export function routeErrorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

// Only a 429 carries a usable Retry-After for query backoff.
function retryAfterMs(res: Response): number | undefined {
  if (res.status !== 429) return undefined
  const secs = Number(res.headers.get('Retry-After'))
  return Number.isFinite(secs) && secs > 0 ? secs * 1000 : undefined
}

// Reads the `{"error": "..."}` body shape every internal/api handler's
// writeError produces, falling back to a generic message if the body
// isn't JSON or has no `error` field (e.g. a proxy-generated error page
// in front of the control plane).
export async function readErrorMessage(
  res: Response,
  fallback: string,
): Promise<string> {
  const body = (await res.json().catch(() => null)) as {
    error?: string
    message?: string
    code?: string
    fix?: ApiErrorFix
    request_id?: string
    needs?: string
    capability?: string
    zones?: string[]
    environment?: string
    suggested_port?: number
    violations?: ApiPolicyViolation[]
  } | null
  // Plain writeError bodies carry error plus code, typed ones message plus code.
  const text = body?.message ?? body?.error
  if (body?.code && text && !body.error?.startsWith('demo_')) {
    if (typedDetails.size >= MAX_TYPED_DETAILS) typedDetails.clear()
    typedDetails.set(text, {
      code: body.code,
      fix: body.fix,
      requestId: body.request_id,
      needs: body.needs,
      environment: body.environment,
      capability: body.capability,
      zones: body.zones,
      suggestedPort: body.suggested_port,
      violations: body.violations,
      retryAfterMs: retryAfterMs(res),
    })
    return text
  }
  // Demo gate bodies carry a machine code in `error` and the human text in `message`.
  if (body?.error?.startsWith('demo_') && body.message) {
    // Keep the code on the ApiError so the query client can treat it as final.
    typedDetails.set(body.message, { code: body.error })
    return body.message
  }
  return body?.error ?? fallback
}

export interface ExistingVolumeInfo {
  name: string
  size_bytes: number
  mounted: boolean
}

// Thrown by createDatabase when a deleted database of the same name left its
// data volume behind, so the form can ask reuse or discard instead of failing.
export class ExistingVolumeError extends ApiError {
  readonly volumes: ExistingVolumeInfo[]

  constructor(message: string, volumes: ExistingVolumeInfo[]) {
    super(409, message)
    this.name = 'ExistingVolumeError'
    this.volumes = volumes
  }
}
