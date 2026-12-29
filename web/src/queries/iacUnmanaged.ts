// GET /api/v1/iac/unmanaged: apps and databases that no stack owns.

import { queryOptions } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { stackKeys } from './stacks'

export interface IacUnmanaged {
  apps: { name: string; app?: string; project_id?: string }[]
  databases: { name: string; engine: string; project_id?: string }[]
}

export function iacUnmanagedQueryOptions() {
  return queryOptions({
    queryKey: [...stackKeys.all, 'unmanaged'] as const,
    queryFn: async ({ signal }): Promise<IacUnmanaged> => {
      return apiRequest<IacUnmanaged>('/api/v1/iac/unmanaged', {
        fallbackMessage: 'unmanaged failed',
        signal,
      })
    },
  })
}

// ref: c9d4df5e3f39
