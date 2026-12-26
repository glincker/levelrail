// Server facts: GET /api/v1/nodes/inventory (internal/api/node_inventory.go).
import { useQuery } from '@tanstack/react-query'
import { ApiError, readErrorMessage } from '../lib/apiError'

export type OSSupport = 'supported' | 'ending' | 'ended' | 'unknown'

export interface NodeInventoryItem {
  node_id: string
  name: string
  status: string
  address?: string
  mesh_address?: string
  provider?: string
  region?: string
  os?: string
  arch?: string
  os_id?: string
  os_version?: string
  os_name?: string
  kernel?: string
  docker_version?: string
  cpu_cores?: number
  memory_total_bytes?: number
  disk_total_bytes?: number
  disks?: string[]
  // Absent means unknown.
  boot_unix_seconds?: number
  interfaces?: { name: string; addresses: string[] }[]
  reported: boolean
  updated_at?: string
  os_support: OSSupport
  os_support_until?: string
}

export function useNodeInventory(enabled: boolean) {
  return useQuery({
    queryKey: ['node-inventory'],
    enabled,
    queryFn: async ({ signal }) => {
      const res = await fetch('/api/v1/nodes/inventory', { signal })
      if (!res.ok) {
        throw new ApiError(
          res.status,
          await readErrorMessage(res, `fetch inventory failed: ${res.status}`),
        )
      }
      const body = (await res.json()) as { items: NodeInventoryItem[] | null }
      return body.items ?? []
    },
  })
}

// ref: c7f8f03fa1d4
