// Shared by the pages that read one per-app route for every app.

import { useQuery } from '@tanstack/react-query'
import { appListQueryOptions } from './apps'
import { ApiError } from '../lib/apiError'
import { createLimiter } from '../lib/limitConcurrency'

export const limitAppRead = createLimiter(4)

// An app the caller cannot read, or without the feature, is left out quietly.
export function isHiddenFromCaller(error: unknown): boolean {
  return error instanceof ApiError && [403, 404].includes(error.status)
}

export function useAppNames() {
  const apps = useQuery(appListQueryOptions())
  return { apps, names: apps.data?.map((a) => a.name) ?? [] }
}

interface FanOutResult {
  isPending: boolean
  error: unknown
  refetch: () => unknown
}

export function fanOutState(results: readonly FanOutResult[]) {
  const failed = results.filter((r) => r.error && !isHiddenFromCaller(r.error))
  return {
    pending: results.filter((r) => r.isPending).length,
    total: results.length,
    failed: failed.length,
    retry: () => {
      failed.forEach((r) => void r.refetch())
    },
  }
}

// One fleet request stands for every app, so the counts stay per app.
export function batchState(query: FanOutResult, total: number) {
  const failed = query.error && !isHiddenFromCaller(query.error)
  return {
    pending: query.isPending ? total : 0,
    total,
    failed: failed ? Math.max(total, 1) : 0,
    retry: () => {
      if (failed) void query.refetch()
    },
  }
}

// ref: f0b4cfe43533
