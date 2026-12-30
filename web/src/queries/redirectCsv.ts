// Redirect CSV export and import, same routes and columns as the CLI's
// `domains redirects export|import` (cmd/levelrail-cli/domains_redirects_csv.go).

import { ApiError } from '../lib/apiError'
import { saveCsvText, toCsv } from '../lib/csvExport'
import { parseCsv } from './auditLog'
import {
  fetchDomainRedirect,
  type SetDomainRedirectRequest,
} from './domainRedirect'
import { fetchDomains, domainKeys } from './domains'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

const HEADER = ['app', 'domain', 'target_url', 'status_code']
const STATUSES = [301, 302, 307, 308]
// Mirrors trafficpolicy.MaxHops.
const MAX_HOPS = 8

export type RedirectProblemCode =
  | 'header'
  | 'columns'
  | 'status'
  | 'required'
  | 'target'
  | 'repeated'
  | 'notOwned'
  | 'self'
  | 'loop'
  | 'tooLong'

export interface RedirectProblem {
  code: RedirectProblemCode
  line: number
  values?: Record<string, string | number>
}

export interface RedirectRow {
  line: number
  app: string
  domain: string
  target: string
  status: number
}

export type RedirectAction = 'add' | 'change' | 'unchanged'

export interface PlannedRedirect extends RedirectRow {
  action: RedirectAction
  // The domain as the server spells it, used in the request path.
  savedDomain: string
}

export interface RedirectPlan {
  rows: PlannedRedirect[]
  problems: RedirectProblem[]
}

interface Owner {
  app: string
  domain: string
}

interface Redirect {
  target: string
  status: number
}

export function parseRedirectCsv(text: string): {
  rows: RedirectRow[]
  problems: RedirectProblem[]
} {
  const records = parseCsv(text.replace(/^\uFEFF/, ''))
  const header = (records[0] ?? []).map((h) => h.trimStart())
  if (header.join('\n') !== HEADER.join('\n')) {
    return { rows: [], problems: [{ code: 'header', line: 1 }] }
  }
  const rows: RedirectRow[] = []
  const problems: RedirectProblem[] = []
  const seen = new Map<string, number>()
  let nextLine = 2
  for (const record of records.slice(1)) {
    const line = nextLine
    nextLine += record.join('').split('\n').length
    if (record.length === 1 && record[0] === '') continue
    if (record.length !== HEADER.length) {
      problems.push({ code: 'columns', line, values: { got: record.length } })
      continue
    }
    const [app = '', domain = '', target = '', status = ''] = record.map((v) =>
      v.trim(),
    )
    const code = status === '' ? 301 : Number(status)
    if (!STATUSES.includes(code)) {
      problems.push({ code: 'status', line })
      continue
    }
    const host = domain.toLowerCase()
    const first = seen.get(host)
    if (!app || !host) problems.push({ code: 'required', line })
    else if (!targetHost(target)) problems.push({ code: 'target', line })
    else if (first !== undefined) {
      problems.push({
        code: 'repeated',
        line,
        values: { domain: host, first },
      })
    } else {
      seen.set(host, line)
      rows.push({ line, app, domain: host, target, status: code })
    }
  }
  return { rows, problems }
}

// Empty unless target is an absolute http or https URL.
function targetHost(target: string): string {
  if (!/^https?:\/\//i.test(target)) return ''
  try {
    return new URL(target).hostname.toLowerCase()
  } catch {
    return ''
  }
}

function loopProblem(
  after: Map<string, Redirect>,
  from: string,
  to: string,
  line: number,
): RedirectProblem | null {
  if (from === to) return { code: 'self', line, values: { domain: from } }
  let host = to
  for (let i = 0; i < MAX_HOPS; i++) {
    const redirect = after.get(host)
    if (!redirect) return null
    const next = targetHost(redirect.target)
    if (next === from) {
      return { code: 'loop', line, values: { target: to, domain: from } }
    }
    host = next
  }
  return { code: 'tooLong', line, values: { domain: to } }
}

export function planRedirects(
  rows: RedirectRow[],
  owned: Map<string, Owner>,
  current: Map<string, Redirect>,
): RedirectPlan {
  const after = new Map(current)
  for (const row of rows) after.set(row.domain, row)
  const planned: PlannedRedirect[] = []
  const problems: RedirectProblem[] = []
  for (const row of rows) {
    const owner = owned.get(row.domain)
    if (!owner || owner.app !== row.app) {
      problems.push({
        code: 'notOwned',
        line: row.line,
        values: { domain: row.domain, app: row.app },
      })
      continue
    }
    const old = current.get(row.domain)
    const action: RedirectAction = !old
      ? 'add'
      : old.target === row.target && old.status === row.status
        ? 'unchanged'
        : 'change'
    planned.push({ ...row, action, savedDomain: owner.domain })
    const problem = loopProblem(
      after,
      row.domain,
      targetHost(row.target),
      row.line,
    )
    if (problem) problems.push(problem)
  }
  return { rows: planned, problems }
}

async function readRedirects() {
  const owned = new Map<string, Owner>()
  for (const d of await fetchDomains()) {
    if (d.automatic || d.preview || !d.service_name) continue
    if (d.kind && d.kind !== 'app') continue
    owned.set(d.domain.toLowerCase(), {
      app: d.service_name,
      domain: d.domain,
    })
  }
  const current = new Map<string, Redirect>()
  for (const [host, owner] of owned) {
    try {
      const rd = await fetchDomainRedirect(owner.app, owner.domain)
      if (rd.enabled) {
        current.set(host, {
          target: rd.target_url ?? '',
          status: rd.status_code,
        })
      }
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 404)) throw e
    }
  }
  return { owned, current }
}

export function useExportRedirects() {
  return useApiMutation({
    invalidate: [],
    fn: async () => {
      const { owned, current } = await readRedirects()
      const lines = [...current.keys()].sort().map((host) => {
        const owner = owned.get(host)
        const rd = current.get(host)
        return [
          owner?.app ?? '',
          owner?.domain ?? host,
          rd?.target ?? '',
          String(rd?.status ?? ''),
        ]
      })
      saveCsvText('redirects.csv', toCsv([HEADER, ...lines]))
      return lines.length
    },
  })
}

export function usePreviewRedirects() {
  return useApiMutation({
    invalidate: [],
    fn: async (file: File): Promise<RedirectPlan> => {
      const parsed = parseRedirectCsv(await file.text())
      if (parsed.problems.some((p) => p.code === 'header')) {
        return { rows: [], problems: parsed.problems }
      }
      const { owned, current } = await readRedirects()
      const plan = planRedirects(parsed.rows, owned, current)
      return {
        rows: plan.rows,
        problems: [...parsed.problems, ...plan.problems],
      }
    },
  })
}

export class RedirectApplyError extends Error {
  readonly line: number
  readonly applied: number

  constructor(line: number, applied: number, message: string) {
    super(message)
    this.name = 'RedirectApplyError'
    this.line = line
    this.applied = applied
  }
}

export function useApplyRedirects() {
  const keys = [domainKeys.all, ['apps']]
  return useApiMutation({
    // A failed run may have applied some rows.
    invalidate: keys,
    invalidateOnError: keys,
    fn: async (rows: PlannedRedirect[]) => {
      let applied = 0
      for (const row of rows) {
        if (row.action === 'unchanged') continue
        const body: SetDomainRedirectRequest = {
          target_url: row.target,
          status_code: row.status,
        }
        try {
          await apiRequest(
            `/api/v1/apps/${encodeURIComponent(row.app)}/domains/${encodeURIComponent(row.savedDomain)}/redirect`,
            { method: 'PUT', body, fallbackMessage: 'set redirect failed' },
          )
        } catch (e) {
          throw new RedirectApplyError(
            row.line,
            applied,
            e instanceof Error ? e.message : String(e),
          )
        }
        applied++
      }
      return applied
    },
  })
}

// ref: 0117861e8afe
