import type { PipelineTestFilterKind } from '../types/pipelineTests'

export const TEST_PAGE_SIZE = 50

export interface PipelineTestsSearch {
  filter?: PipelineTestFilterKind
  q?: string
  job?: string
  ref?: string
  test?: number
  offset?: number
}

function text(v: unknown): string | undefined {
  if (typeof v === 'number') return String(v)
  return typeof v === 'string' && v !== '' ? v : undefined
}

function positive(v: unknown): number | undefined {
  const n = Number(v)
  return Number.isSafeInteger(n) && n > 0 ? n : undefined
}

// Defaults stay out of the URL, so a plain link shows every test.
export function parsePipelineTestsSearch(
  search: Record<string, unknown>,
): PipelineTestsSearch {
  const filter = search.filter
  return {
    filter:
      filter === 'flaky' || filter === 'new_failures' ? filter : undefined,
    q: text(search.q),
    job: text(search.job),
    ref: text(search.ref),
    test: positive(search.test),
    offset: positive(search.offset),
  }
}

export function pipelineTestsQuery(search: PipelineTestsSearch): string {
  const params = new URLSearchParams({ limit: String(TEST_PAGE_SIZE) })
  if (search.filter) params.set('filter', search.filter)
  if (search.q) params.set('q', search.q)
  if (search.job) params.set('job', search.job)
  if (search.ref) params.set('ref', search.ref)
  if (search.offset) params.set('offset', String(search.offset))
  return params.toString()
}

// ref: 18718bd3ad47
