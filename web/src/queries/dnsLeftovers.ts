import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { useApiMutation } from './useApiMutation'

export interface DnsLeftover {
  name: string
  fqdn: string
  type: string
  values: string[]
  group: 'in_use' | 'unserved' | 'missing_target' | 'elsewhere'
  reason: string
  app?: string
  deletable: boolean
}

export interface DnsLeftovers {
  zone: string
  address_known: boolean
  public_addresses: string[]
  restricted: boolean
  references_checked: boolean
  zone_is_base?: boolean
  records: DnsLeftover[]
}

export interface DnsLeftoverResult {
  name: string
  type: string
  result: string
  error?: string
}

export interface DnsLeftoverDeletion {
  deleted: number
  results: DnsLeftoverResult[]
}

function base(zone: string): string {
  return `/api/v1/dns/zones/${encodeURIComponent(zone)}`
}

async function readJson<T>(res: Response): Promise<T> {
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  return (await res.json()) as T
}

// Saves the zone before anything is removed; a failure here stops the delete.
async function saveZoneBackup(zone: string): Promise<void> {
  const res = await fetch(`${base(zone)}/records/export?format=json`)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `request failed: ${res.status}`),
    )
  }
  const href = URL.createObjectURL(await res.blob())
  const link = document.createElement('a')
  link.href = href
  link.download = `${zone}-before-delete.json`
  link.click()
  // Revoking at once can cancel the download in some browsers.
  setTimeout(() => URL.revokeObjectURL(href), 60_000)
}

export function useDnsLeftovers(zone: string) {
  return useQuery({
    queryKey: ['dns', 'leftovers', zone],
    queryFn: async () =>
      readJson<DnsLeftovers>(await fetch(`${base(zone)}/leftovers`)),
  })
}

export function useDeleteDnsLeftovers(zone: string) {
  return useApiMutation({
    fn: async (records: DnsLeftover[]) => {
      await saveZoneBackup(zone)
      const picked = records.map(({ name, type, values }) => ({
        name,
        type,
        values,
      }))
      return readJson<DnsLeftoverDeletion>(
        await fetch(`${base(zone)}/leftovers/delete`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ records: picked }),
        }),
      )
    },
    invalidate: [['dns']],
    invalidateOnError: [['dns']],
  })
}

// ref: 7f1bfe498368
