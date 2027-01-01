import { useQuery } from '@tanstack/react-query'
import { useApiMutation } from './useApiMutation'
import { stackKeys } from './stacks'
import { apiRequest } from '@/lib/apiRequest'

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

export function useStackQuarantine(name: string) {
  return useQuery({
    queryKey: key(name),
    retry: false,
    queryFn: async ({ signal }) =>
      (
        await apiRequest<{ quarantine?: StackQuarantineRow[] | null }>(
          base(name),
          { signal, fallbackMessage: 'stack quarantine request failed' },
        )
      ).quarantine ?? [],
  })
}

export function useResolveStackQuarantine(name: string) {
  return useApiMutation({
    fn: (id: number) =>
      apiRequest<unknown>(`${base(name)}/${String(id)}/resolve`, {
        method: 'POST',
        body: { confirm: name },
        fallbackMessage: 'stack quarantine request failed',
      }),
    invalidate: [key(name)],
  })
}

// ref: e9dda8526362
