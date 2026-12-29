import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { stackKeys } from './stacks'
import { readSignal } from '../lib/apiRequest'

export interface StackQuarantineRow {
  id: number
  account: string
  reason: string
  fence: number
  created_at: string
}

const base = (name: string) =>
  `/api/v1/stacks/${encodeURIComponent(name)}/cloud-state/quarantine`

const key = (name: string) => [...stackKeys.detail(name), 'quarantine'] as const

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
  }
  return (await res.json()) as T
}

export function useStackQuarantine(name: string) {
  return useQuery({
    queryKey: key(name),
    retry: false,
    queryFn: async ({ signal }) =>
      (
        await request<{ quarantine?: StackQuarantineRow[] | null }>(
          base(name),
          { signal: readSignal(signal) },
        )
      ).quarantine ?? [],
  })
}

export function useResolveStackQuarantine(name: string) {
  return useApiMutation({
    fn: (id: number) =>
      request<unknown>(`${base(name)}/${String(id)}/resolve`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ confirm: name }),
      }),
    invalidate: [key(name)],
  })
}

// ref: e9dda8526362
