// GET /api/v1/databases/{name}/advisor (internal/api/database_advisor.go). Needs
// sensitive read and query access, so a 403 is a normal answer here.

import { useQuery } from '@tanstack/react-query'
import { databaseKeys } from './databases'
import { ApiError, readErrorMessage, shouldRetryQuery } from '../lib/apiError'

export interface AdvisorFinding {
  id: string
  kind: string
  severity: 'info' | 'warn' | 'critical'
  title: string
  object?: string
  evidence?: Record<string, unknown>
  suggestion?: string
  docs?: string
}

export interface AdvisorReport {
  engine: string
  checked_at: string
  findings: AdvisorFinding[] | null
  truncated: boolean
}

// Only these suggestions open with a complete statement; others hold placeholders or end a session.
const STATEMENT_KINDS = new Set([
  'unused_index',
  'missing_fk_index',
  'dead_tuples',
])

// Same rule as advisorStatement in cmd/levelrail-cli/databases_advisor.go.
export function advisorStatement(finding: AdvisorFinding): string {
  const text = finding.suggestion ?? ''
  if (!STATEMENT_KINDS.has(finding.kind)) return ''
  let quoted = false
  for (let i = 0; i < text.length; i++) {
    if (text[i] === '"') quoted = !quoted
    else if (text[i] === ';' && !quoted) return text.slice(0, i + 1)
  }
  return ''
}

async function fetchDatabaseAdvisor(name: string): Promise<AdvisorReport> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/advisor`,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `fetch advisor failed: ${res.status}`),
    )
  }
  return (await res.json()) as AdvisorReport
}

export function useDatabaseAdvisor(name: string, enabled: boolean) {
  return useQuery({
    queryKey: [...databaseKeys.detail(name), 'advisor'] as const,
    queryFn: () => fetchDatabaseAdvisor(name),
    enabled,
    staleTime: 60_000,
    retry: (count, error) =>
      !(error instanceof ApiError && error.status < 500) &&
      shouldRetryQuery(count, error),
  })
}

// ref: f0beab65f799
