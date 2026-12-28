// GET and PUT /api/v1/databases/{name}/masking (internal/api/database_masking.go).
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { databaseKeys } from './databases'
import { useApiMutation } from './useApiMutation'
import { readSignal } from '../lib/apiRequest'

export const MASK_TRANSFORMS = [
  'null',
  'hash',
  'fake_email',
  'fake_name',
  'fixed',
] as const

export type MaskTransform = (typeof MASK_TRANSFORMS)[number]

export interface MaskingRule {
  schema?: string
  table: string
  column: string
  transform: MaskTransform
  value?: string
}

export interface DatabaseMasking {
  database: string
  engine: string
  supported: boolean
  version: number
  rules: MaskingRule[]
  updated_by?: string
  updated_at?: string
}

const maskingKey = (name: string) =>
  [...databaseKeys.detail(name), 'masking'] as const

async function call(
  name: string,
  init?: RequestInit,
): Promise<DatabaseMasking> {
  const res = await fetch(
    `/api/v1/databases/${encodeURIComponent(name)}/masking`,
    init,
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `masking failed: ${res.status}`),
    )
  }
  return (await res.json()) as DatabaseMasking
}

export function useDatabaseMasking(name: string) {
  return useQuery({
    queryKey: maskingKey(name),
    queryFn: ({ signal }) => call(name, { signal: readSignal(signal) }),
    retry: false,
  })
}

// PUT replaces the whole list, so the response is the new truth.
export function useSetDatabaseMasking(name: string) {
  const queryClient = useQueryClient()
  return useApiMutation<DatabaseMasking, MaskingRule[]>({
    fn: (rules) =>
      call(name, {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ rules }),
      }),
    invalidate: [],
    onSuccess: (data) => {
      queryClient.setQueryData(maskingKey(name), data)
    },
  })
}

// ref: 70863d60d6e9
