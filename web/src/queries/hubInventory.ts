import { keepPreviousData, queryOptions, useQuery } from '@tanstack/react-query'
import { ApiError } from '../lib/apiError'
import { pollMs } from '../lib/pollTier'

// Matches GET /api/v1/hubs/inventory (root only): normalized rows from every connected hub.
export const HUB_INVENTORY_KINDS = [
  'server',
  'firewall',
  'network',
  'volume',
  'dns_zone',
  'load_balancer',
] as const
export type HubInventoryKind = (typeof HUB_INVENTORY_KINDS)[number]

export interface HubInventoryRow {
  hub: string
  kind: string
  id: string
  name: string
  region: string
  state: string
  public_ip?: string
  private_ip?: string
  labels: Record<string, string> | null
  monthly_cost?: number
  linked_node?: { id: string; name: string }
  linked_app?: string
  url: string
}

export interface HubInventoryPage {
  items: HubInventoryRow[]
  total: number
  summary: {
    by_hub: Record<string, number>
    by_kind: Record<string, number>
    monthly_cost?: number
  }
  errors: { hub: string; error: string }[]
}

export interface HubInventoryFilters {
  hub: string
  kind: string
  region: string
  q: string
  unlinked: boolean
}

// Page size is a deployment knob, never a literal in a component.
export const HUB_INVENTORY_PAGE_SIZE = (() => {
  const n = Number(import.meta.env.VITE_HUB_INVENTORY_PAGE_SIZE)
  return Number.isFinite(n) && n > 0 ? Math.floor(n) : 50
})()

export function hubInventoryQueryOptions(
  f: HubInventoryFilters,
  limit: number,
  offset: number,
) {
  return queryOptions({
    queryKey: ['hubs', 'inventory', f, limit, offset] as const,
    retry: false,
    staleTime: pollMs('steady'),
    placeholderData: keepPreviousData,
    queryFn: async ({ signal }): Promise<HubInventoryPage> => {
      const p = new URLSearchParams({
        limit: String(limit),
        offset: String(offset),
      })
      if (f.hub) p.set('hub', f.hub)
      if (f.kind) p.set('kind', f.kind)
      if (f.region) p.set('region', f.region)
      if (f.q) p.set('q', f.q)
      if (f.unlinked) p.set('unlinked', 'true')
      const res = await fetch(`/api/v1/hubs/inventory?${p.toString()}`, {
        signal,
      })
      if (!res.ok)
        throw new ApiError(
          res.status,
          `fetch hub inventory failed: ${res.status}`,
        )
      const body = (await res.json()) as Partial<HubInventoryPage>
      return {
        items: Array.isArray(body.items) ? body.items : [],
        total: body.total ?? 0,
        summary: {
          by_hub: body.summary?.by_hub ?? {},
          by_kind: body.summary?.by_kind ?? {},
          monthly_cost: body.summary?.monthly_cost,
        },
        errors: Array.isArray(body.errors) ? body.errors : [],
      }
    },
  })
}

export function useHubInventory(
  f: HubInventoryFilters,
  limit: number,
  offset: number,
) {
  return useQuery(hubInventoryQueryOptions(f, limit, offset))
}

// ref: 58a4c1486623
