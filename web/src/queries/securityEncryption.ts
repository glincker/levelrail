import { queryOptions } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { readSignal } from '../lib/apiRequest'

export type EncryptionState = 'encrypted' | 'not_encrypted' | 'unknown'

export interface EncryptionRow {
  id: string
  name?: string
  aspect?: string
  state: EncryptionState
  code: string
  reason: string
  how_to?: string
  link?: string
  expires_at?: string
}

export interface EncryptionSection {
  id: string
  total: number
  rows: EncryptionRow[]
}

export interface EncryptionReport {
  checked_at: string
  sections: EncryptionSection[]
}

export const encryptionKey = ['security', 'encryption'] as const

export function encryptionQueryOptions() {
  return queryOptions({
    queryKey: encryptionKey,
    queryFn: async ({ signal }): Promise<EncryptionReport> => {
      const res = await fetch('/api/v1/security/encryption', {
        credentials: 'same-origin',
        signal: readSignal(signal),
      })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, 'request failed'),
        )
      }
      return (await res.json()) as EncryptionReport
    },
  })
}

// ref: c5f5d3e1e2ef
