import {
  EMPTY_DEPLOY_FILTERS,
  type DeployAttemptFilters,
} from './deployAttemptFilter'
import type { DeployKindFilter } from './deployHistorySummary'
import type { LogFilter, LogLevelFilter } from './logFilter'

// View state lives in the URL so Back from a log, a reload or a shared link keeps it.
const KINDS: readonly DeployKindFilter[] = [
  'all',
  'failed',
  'succeeded',
  'rollbacks',
]
const LEVELS: readonly LogLevelFilter[] = [
  'all',
  'errors',
  'warnings',
  'info',
  'debug',
]

function readParams(): URLSearchParams {
  return new URLSearchParams(window.location.search)
}

/** Replaces the current history entry; an empty value drops the parameter. */
function writeParams(values: Record<string, string>) {
  const url = new URL(window.location.href)
  for (const [key, value] of Object.entries(values)) {
    if (value) url.searchParams.set(key, value)
    else url.searchParams.delete(key)
  }
  if (url.href === window.location.href) return
  window.history.replaceState(
    window.history.state,
    '',
    `${url.pathname}${url.search}${url.hash}`,
  )
}

export function readHistoryView(): {
  filters: DeployAttemptFilters
  kind: DeployKindFilter
} {
  const p = readParams()
  return {
    filters: {
      ...EMPTY_DEPLOY_FILTERS,
      query: p.get('dq') ?? '',
      branch: p.get('dbranch') ?? '',
      author: p.get('dauthor') ?? '',
      status: p.get('dstatus') ?? '',
    },
    kind: KINDS.find((k) => k === p.get('dkind')) ?? 'all',
  }
}

export function writeHistoryView(
  filters: DeployAttemptFilters,
  kind: DeployKindFilter,
) {
  writeParams({
    dq: filters.query,
    dbranch: filters.branch,
    dauthor: filters.author,
    dstatus: filters.status,
    dkind: kind === 'all' ? '' : kind,
  })
}

export function readLogView(): LogFilter {
  const p = readParams()
  return {
    text: p.get('logq') ?? '',
    stderrOnly: false,
    level: LEVELS.find((l) => l === p.get('loglevel')) ?? 'all',
  }
}

export function writeLogView({ text, level = 'all' }: LogFilter) {
  writeParams({ logq: text, loglevel: level === 'all' ? '' : level })
}

export function deployPageURL(appName: string, deployId: string): string {
  return `${window.location.origin}/apps/${encodeURIComponent(appName)}/deploys/${encodeURIComponent(deployId)}/logs`
}

// ref: 868967f8a56d
