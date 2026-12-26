// Fetcher and hook for GET /api/v1/audit-log (internal/api/audit.go):
// every recorded write/deploy/root-tier request, newest first,
// cursor-paginated by `before` (an RFC3339 timestamp) rather than an
// offset, so a large table never gets slower to page through.

import {
  queryOptions,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { toCsv } from '../lib/csvExport'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { pollMs } from '@/lib/pollTier'

export {
  AUDIT_RANGES,
  isAuditRange,
  sinceForRange,
  type AuditRange,
} from '../lib/auditRange'

export interface AuditLogEntry {
  id: string
  actor_type: string
  actor_id: string
  actor_name: string
  ability: string
  method: string
  path: string
  status_code: number
  remote_addr: string
  created_at: string
  client_kind: string
  // Set when the request used a token labeled as an AI agent.
  agent_name?: string
  agent_client?: string
  // Human an AI turn acted for, as user:<id>.
  on_behalf_of?: string
  // Stable event name such as device_login.expired, set on lifecycle rows.
  action?: string
}

export const auditLogKeys = {
  all: ['audit-log'] as const,
  list: (before?: string) =>
    [...auditLogKeys.all, 'list', before ?? null] as const,
  scoped: (path: string, method: string) =>
    [...auditLogKeys.all, 'scoped', path, method] as const,
}

export interface AuditLogQueryOptions {
  limit?: number
  before?: string
  path?: string
  method?: string
  clientKind?: string
  search?: string
  failedOnly?: boolean
  agent?: string
  // Stable agent identity id, matches every token that agent has used.
  agentId?: string
  // Event name or family, for example device_login.
  action?: string
  // RFC3339 bounds on created_at: since inclusive, until exclusive.
  since?: string
  until?: string
  actor?: string
}

// buildAuditLogParams is the one place that turns AuditLogQueryOptions
// into GET /api/v1/audit-log's query string, shared by fetchAuditLog and
// auditLogExportURL so the CSV export can't drift from the JSON list's
// own filter params.
export function buildAuditLogParams(
  opts: AuditLogQueryOptions,
): URLSearchParams {
  const params = new URLSearchParams()
  if (opts.limit) params.set('limit', String(opts.limit))
  if (opts.before) params.set('before', opts.before)
  if (opts.path) params.set('path', opts.path)
  if (opts.method) params.set('method', opts.method)
  if (opts.clientKind) params.set('client_kind', opts.clientKind)
  const search = opts.search?.trim()
  if (search) params.set('q', search)
  if (opts.failedOnly) params.set('status', 'failed')
  if (opts.agent) params.set('agent', opts.agent)
  if (opts.agentId) params.set('agent_id', opts.agentId)
  if (opts.action) params.set('action', opts.action)
  if (opts.since) params.set('since', opts.since)
  if (opts.until) params.set('until', opts.until)
  const actor = opts.actor?.trim()
  if (actor) params.set('actor', actor)
  return params
}

// CLIENT_KIND_OPTIONS mirrors internal/api's ClientKindCLI/Dashboard/MCP/API
// constants: the caller surfaces the audit log's Client column and filter
// can show, in the same order the CLI's own --client-kind flag documents.
export const CLIENT_KIND_LABELS: Record<string, string> = {
  cli: 'CLI',
  dashboard: 'Dashboard',
  mcp: 'MCP',
  api: 'API',
}

export const CLIENT_KIND_OPTIONS = ['cli', 'dashboard', 'mcp', 'api'] as const

export async function fetchAuditLog(
  opts: AuditLogQueryOptions = {},
): Promise<AuditLogEntry[]> {
  const qs = buildAuditLogParams(opts).toString()
  const res = await fetch(`/api/v1/audit-log${qs ? `?${qs}` : ''}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch audit log failed: ${res.status}`),
    )
  }
  return ((await res.json()) as AuditLogEntry[] | null) ?? []
}

// AgentActivityEntry is an audit row from a token, MCP or API client or AI agent,
// tagged server-side with the deploy approval it decided.
export interface AgentActivityEntry extends AuditLogEntry {
  approval_id?: string
  approval_decision?: string
}

export async function fetchAgentActivity(
  opts: AuditLogQueryOptions = {},
): Promise<AgentActivityEntry[]> {
  const qs = buildAuditLogParams(opts).toString()
  const res = await fetch(`/api/v1/agent-activity${qs ? `?${qs}` : ''}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch agent activity failed: ${res.status}`),
    )
  }
  return ((await res.json()) as AgentActivityEntry[] | null) ?? []
}

// AUDIT_LOG_EXPORT_LIMIT mirrors internal/api/audit.go's own
// maxAuditLogLimit: the export always asks for the server's largest
// allowed page rather than whatever page size the live table happens to
// be showing, since an export is meant to be as complete as one request
// can make it.
export const AUDIT_LOG_EXPORT_LIMIT = 200

// auditLogExportURL builds GET /api/v1/audit-log?format=csv's URL for
// the current filter state (path/method), reusing buildAuditLogParams
// rather than re-deriving the query string. Consumed as a plain <a href
// download> browser navigation, not a fetch: the response is a raw CSV
// file, not JSON, the same reasoning backupDownloadURL's own doc comment
// gives for the backup download link, and auth rides along on the same
// httpOnly session cookie.
export function auditLogExportURL(
  opts: Omit<AuditLogQueryOptions, 'limit' | 'before'> = {},
): string {
  const params = buildAuditLogParams({ ...opts, limit: AUDIT_LOG_EXPORT_LIMIT })
  params.set('format', 'csv')
  return `/api/v1/audit-log?${params.toString()}`
}

// parseCsv reads RFC 4180 text, quoted fields may hold commas and newlines.
export function parseCsv(text: string): string[][] {
  const rows: string[][] = []
  let row: string[] = []
  let field = ''
  let quoted = false
  for (let i = 0; i < text.length; i++) {
    const c = text[i]
    if (quoted) {
      if (c === '"' && text[i + 1] === '"') {
        field += '"'
        i++
      } else if (c === '"') {
        quoted = false
      } else {
        field += c
      }
    } else if (c === '"') {
      quoted = true
    } else if (c === ',') {
      row.push(field)
      field = ''
    } else if (c === '\n' || c === '\r') {
      if (c === '\r' && text[i + 1] === '\n') i++
      row.push(field)
      rows.push(row)
      row = []
      field = ''
    } else {
      field += c
    }
  }
  if (field !== '' || row.length > 0) {
    row.push(field)
    rows.push(row)
  }
  return rows
}

const CSV_ID_COLUMN = 0
const CSV_TIME_COLUMN = 9

// One nanosecond past a fixed-width audit timestamp, so the exclusive
// `before` cursor re-reads rows tied with the last one (deduped by id).
export function nextAuditCursor(createdAt: string): string | null {
  const m = /^(.*\.)(\d{9})Z$/.exec(createdAt)
  const head = m?.[1]
  const frac = m?.[2]
  if (!head || !frac) return null
  const bumped = (BigInt(frac) + 1n).toString().padStart(9, '0')
  if (bumped.length > 9) {
    const t = Date.parse(head.slice(0, -1) + 'Z')
    if (Number.isNaN(t)) return null
    return new Date(t + 1000).toISOString().replace('.000Z', '.000000000Z')
  }
  return `${head}${bumped}Z`
}

// fetchAuditLogCsvAll pages the CSV export with `before` until the server
// stops reporting X-Audit-Truncated, so the download holds every match.
export async function fetchAuditLogCsvAll(
  opts: Omit<AuditLogQueryOptions, 'limit' | 'before'> = {},
): Promise<string> {
  let before: string | undefined
  let header: string[] | null = null
  const seen = new Set<string>()
  const out: string[][] = []
  for (;;) {
    const params = buildAuditLogParams({
      ...opts,
      limit: AUDIT_LOG_EXPORT_LIMIT,
      before,
    })
    params.set('format', 'csv')
    const res = await fetch(`/api/v1/audit-log?${params.toString()}`)
    if (!res.ok) {
      throw new ApiError(
        res.status,
        await readErrorMessage(res, `export audit log failed: ${res.status}`),
      )
    }
    const recs = parseCsv(await res.text())
    if (recs.length === 0) break
    header ??= recs[0] ?? null
    let added = 0
    for (const r of recs.slice(1)) {
      const id = r[CSV_ID_COLUMN]
      if (id !== undefined && r.length > CSV_TIME_COLUMN && !seen.has(id)) {
        seen.add(id)
        out.push(r)
        added++
      }
    }
    const more = res.headers.get('X-Audit-Truncated') === 'true'
    if (!more || recs.length < 2) break
    const cursor = nextAuditCursor(
      recs[recs.length - 1]?.[CSV_TIME_COLUMN] ?? '',
    )
    if (!cursor || added === 0) {
      throw new Error('export incomplete: could not advance past a page')
    }
    before = cursor
  }
  const all = header ? [header, ...out] : out
  return toCsv(all)
}

export function auditLogQueryOptions(before?: string, clientKind?: string) {
  return queryOptions({
    queryKey: [...auditLogKeys.list(before), clientKind ?? null] as const,
    queryFn: () => fetchAuditLog({ before, clientKind }),
  })
}

export function useAuditLog(before?: string, clientKind?: string) {
  return useQuery(auditLogQueryOptions(before, clientKind))
}

// Scoped to one resource's own config-change trail (internal/api/
// audit.go's ?path/?method filter): EnvEditor's recent-activity panel
// uses this for an app's PUT /api/v1/apps/{name} history. AbilityRoot
// gated same as the unscoped list, so a non-root actor sees this panel
// fail quietly (see EnvActivityPanel) rather than blocking the editor.
export function appConfigActivityQueryOptions(appName: string, limit = 5) {
  const path = `/api/v1/apps/${appName}`
  return queryOptions({
    queryKey: auditLogKeys.scoped(path, 'PUT'),
    queryFn: () => fetchAuditLog({ path, method: 'PUT', limit }),
  })
}

export function useAppConfigActivity(appName: string, limit = 5) {
  return useQuery({
    ...appConfigActivityQueryOptions(appName, limit),
    retry: false,
  })
}

export interface PurgeAuditLogResult {
  deleted: number
}

// purgeAuditLog calls POST /api/v1/audit-log/purge (internal/api/
// audit_retention.go): deletes every entry older than the control
// plane's own configured retention window right now, for an operator who
// wants old entries cleared immediately rather than waiting for the next
// automatic sweep.
export async function purgeAuditLog(): Promise<PurgeAuditLogResult> {
  const res = await fetch('/api/v1/audit-log/purge', { method: 'POST' })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `purge audit log failed: ${res.status}`),
    )
  }
  return (await res.json()) as PurgeAuditLogResult
}

export interface AuditChainProblem {
  seq: number
  reason: string
}

export interface AuditChainReport {
  ok: boolean
  checked: number
  head: number
  checkpoints: number
  unverified: number
  unchained: number
  problems: AuditChainProblem[]
  head_hash?: string
  chain_ok?: boolean
  problems_outside_range?: number
  range_end?: number
  range_end_hash?: string
  first_break?: AuditChainProblem
}

export async function fetchAuditChainReport(
  range: { from?: number; to?: number } = {},
): Promise<AuditChainReport> {
  const params = new URLSearchParams()
  if (range.from) params.set('from', String(range.from))
  if (range.to) params.set('to', String(range.to))
  const qs = params.toString()
  const res = await fetch(`/api/v1/audit-log/verify${qs ? `?${qs}` : ''}`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `verify audit log failed: ${res.status}`),
    )
  }
  return (await res.json()) as AuditChainReport
}

export const auditChainQueryOptions = () =>
  queryOptions({
    queryKey: [...auditLogKeys.all, 'verify'] as const,
    queryFn: () => fetchAuditChainReport(),
    retry: false,
    staleTime: 60_000,
  })

export function usePurgeAuditLog() {
  const queryClient = useQueryClient()
  return useMutation({
    meta: { errorToast: false },
    mutationFn: purgeAuditLog,
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: auditLogKeys.all })
    },
  })
}

export interface AuditAnchorStatus {
  enabled: boolean
  last_exported_seq: number
  last_exported_at?: string
  last_error?: string
  last_error_at?: string
  exported: number
  failed: number
  dropped: number
  queued: number
}

const AUDIT_ANCHOR_REFETCH_MS = pollMs('steady')

export async function fetchAuditAnchorStatus(): Promise<AuditAnchorStatus> {
  const res = await fetch('/api/v1/audit-log/anchor-status')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `audit anchor status failed: ${res.status}`),
    )
  }
  return (await res.json()) as AuditAnchorStatus
}

// A 403 or 404 means this account or server has no anchor status, so stop retrying and polling.
export const auditAnchorStatusQueryOptions = () =>
  queryOptions({
    queryKey: [...auditLogKeys.all, 'anchor-status'] as const,
    queryFn: fetchAuditAnchorStatus,
    retry: false,
    refetchInterval: (query) =>
      query.state.error ? false : AUDIT_ANCHOR_REFETCH_MS,
  })

export interface AuditAnchorKey {
  algorithm: string
  key_id: string
  public_key: string
  fingerprint: string
  install_id: string
}

export async function fetchAuditAnchorKey(): Promise<AuditAnchorKey> {
  const res = await fetch('/api/v1/audit-log/anchor-key')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `audit anchor key failed: ${res.status}`),
    )
  }
  return (await res.json()) as AuditAnchorKey
}

export const auditAnchorKeyQueryOptions = () =>
  queryOptions({
    queryKey: [...auditLogKeys.all, 'anchor-key'] as const,
    queryFn: fetchAuditAnchorKey,
    retry: false,
    staleTime: Infinity,
  })

export interface AuditAnchor {
  v: number
  seq: number
  hash: string
  at: string
  sig: string
}

export interface AuditAnchorReport {
  ok: boolean
  checked: number
  matched: number
  compacted: number
  unverified: number
  live_head: number
  problems: AuditChainProblem[] | null
}

// Mirrors anchorMaxBody in internal/api/audit_anchor.go.
export const AUDIT_ANCHOR_MAX_BYTES = 8 << 20

export async function fetchAuditAnchorHead(): Promise<AuditAnchor> {
  const res = await fetch('/api/v1/audit-log/anchor')
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `audit anchor failed: ${res.status}`),
    )
  }
  return (await res.json()) as AuditAnchor
}

function isAnchor(v: unknown): v is AuditAnchor {
  if (typeof v !== 'object' || v === null) return false
  const a = v as Partial<AuditAnchor>
  return (
    typeof a.seq === 'number' &&
    typeof a.hash === 'string' &&
    typeof a.sig === 'string'
  )
}

// Accepts the JSON lines export or a JSON array, like the CLI. Null means unreadable.
export function parseAuditAnchors(text: string): AuditAnchor[] | null {
  const trimmed = text.trim()
  try {
    const list: unknown[] = trimmed.startsWith('[')
      ? (JSON.parse(trimmed) as unknown[])
      : trimmed
          .split('\n')
          .filter((line) => line.trim() !== '')
          .map((line) => JSON.parse(line) as unknown)
    return list.length > 0 && list.every(isAnchor) ? list : null
  } catch {
    return null
  }
}

export async function checkAuditAnchors(
  anchors: AuditAnchor[],
): Promise<AuditAnchorReport> {
  const res = await fetch('/api/v1/audit-log/anchor-check', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ anchors }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `audit anchor check failed: ${res.status}`),
    )
  }
  return (await res.json()) as AuditAnchorReport
}
