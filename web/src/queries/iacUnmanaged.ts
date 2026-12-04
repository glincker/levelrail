// GET /api/v1/iac/unmanaged: apps and databases that no stack owns.

import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { stackKeys } from './stacks'

export interface IacUnmanaged {
  apps: { name: string; app?: string; project_id?: string }[]
  databases: { name: string; engine: string; project_id?: string }[]
}

export function iacUnmanagedQueryOptions() {
  return queryOptions({
    queryKey: [...stackKeys.all, 'unmanaged'] as const,
    queryFn: async (): Promise<IacUnmanaged> => {
      const res = await fetch('/api/v1/iac/unmanaged')
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `unmanaged failed: ${res.status}`),
        )
      }
      return (await res.json()) as IacUnmanaged
    },
  })
}

// ref: c9d4df5e3f39
