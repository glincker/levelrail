// Asset records of servers and network devices (internal/api/asset_records.go). Root only.
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { apiRequest } from '../lib/apiRequest'
import { useApiMutation } from './useApiMutation'

export const ASSET_FIELDS = [
  'serial',
  'purchased_on',
  'warranty_until',
  'rack',
  'owner',
  'cost',
] as const

export type AssetField = (typeof ASSET_FIELDS)[number]
export type AssetFields = Partial<Record<AssetField, string>>
export type AssetKind = 'server' | 'device'

export interface AssetRecord extends AssetFields {
  kind: AssetKind
  id: string
  name: string
  updated_at?: string
  warranty_status?: 'ended' | 'ending'
}

const KEY = ['asset-records'] as const
const BASE = '/api/v1/asset-records'
export const ASSET_CSV_URL = `${BASE}?format=csv`
const options = { fallbackMessage: 'asset records' }

export function useAssetRecords(enabled: boolean) {
  return useQuery({
    enabled,
    queryKey: KEY,
    queryFn: ({ signal }) =>
      apiRequest<{ items: AssetRecord[] }>(BASE, { ...options, signal }),
    retry: false,
  })
}

export function useSaveAssetRecord(kind: AssetKind, id: string) {
  return useApiMutation<AssetRecord, AssetFields>({
    fn: (body) =>
      apiRequest<AssetRecord>(`${BASE}/${kind}/${encodeURIComponent(id)}`, {
        ...options,
        method: 'PUT',
        body,
      }),
    invalidate: [KEY],
  })
}

export function useImportAssetRecords() {
  return useApiMutation<{ imported: number }, File>({
    fn: async (file) => {
      const res = await fetch(`${BASE}/import`, {
        method: 'POST',
        headers: { 'Content-Type': 'text/csv' },
        body: file,
      })
      if (res.status === 422) {
        const { errors } = (await res.json()) as { errors?: string[] }
        throw new ApiError(res.status, (errors ?? []).slice(0, 5).join('; '))
      }
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `asset records: ${res.status}`),
        )
      }
      return (await res.json()) as { imported: number }
    },
    invalidate: [KEY],
  })
}

// ref: 45cb19b82965
