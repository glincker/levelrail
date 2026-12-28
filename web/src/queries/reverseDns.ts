import { useQuery } from '@tanstack/react-query'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export interface ReverseDnsRow {
  ip: string
  current?: string
  provider?: string
  server_name?: string
  forward_ok: boolean
  matches: boolean
}

interface ReverseDns {
  name: string
  addresses: ReverseDnsRow[]
}

const key = ['reverse-dns'] as const

export function useReverseDns(name: string) {
  return useQuery({
    queryKey: [...key, name],
    queryFn: ({ signal }) =>
      apiRequest<ReverseDns>(
        `/api/v1/reverse-dns?name=${encodeURIComponent(name)}`,
        { signal, fallbackMessage: 'check reverse dns failed' },
      ),
    enabled: name !== '',
    retry: false,
  })
}

export function useSetReverseDns() {
  return useApiMutation({
    meta: { errorToast: false },
    fn: (body: { ip: string; name: string }) =>
      apiRequest<ReverseDns>('/api/v1/reverse-dns', {
        method: 'POST',
        body: { ...body, confirm: body.ip },
        fallbackMessage: 'set reverse dns failed',
      }),
    invalidate: [key],
  })
}

// ref: a55c1628b907
