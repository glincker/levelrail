// Export of several unmanaged resources as one set of stack files
// (GET /api/v1/export). Env values may be literal, so nothing stays cached.

import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import type { IacExportFile, IacExportResult } from './iac'
import { readSignal } from '../lib/apiRequest'

export interface AdoptSelection {
  apps: string[]
  databases: string[]
}

async function exportOne(
  key: 'app' | 'database',
  name: string,
  signal?: AbortSignal,
): Promise<IacExportResult> {
  const q = new URLSearchParams({ [key]: name, include_env_values: 'true' })
  const res = await fetch(`/api/v1/export?${q.toString()}`, {
    signal: readSignal(signal),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `export failed: ${String(res.status)}`),
    )
  }
  return (await res.json()) as IacExportResult
}

export function adoptExportQueryOptions(selection: AdoptSelection) {
  return queryOptions({
    queryKey: ['iac', 'adopt-export', selection] as const,
    queryFn: async ({ signal }): Promise<IacExportResult> => {
      const results = await Promise.all([
        ...selection.apps.map((n) => exportOne('app', n, signal)),
        ...selection.databases.map((n) => exportOne('database', n, signal)),
      ])
      // Shared documents (tags) render the same in each export; keep one.
      const files = new Map<string, IacExportFile>()
      for (const r of results) {
        for (const f of r.files) files.set(f.name, f)
      }
      return {
        files: [...files.values()],
        warnings: [...new Set(results.flatMap((r) => r.warnings ?? []))],
      }
    },
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
  })
}

// ref: d6a415559327
