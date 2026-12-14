import { createFileRoute } from '@tanstack/react-router'
import { cloudflareHubQueryOptions } from '../../queries/cloudflareHub'
import { grantsMeQueryOptions } from '../../queries/cloudflareGrants'
import { overviewQueryOptions } from '../../queries/cloudflareOverview'
import { CloudflareHubPage } from '../../components/cloudflareHub/CloudflareHubPage'

const SEARCH_KEYS = [
  'tab',
  'zone',
  'record',
  'q',
  'id',
  'fzone',
  'faction',
  'fby',
] as const
const ENUM_KEYS: Record<string, readonly string[]> = {
  farea: ['dns', 'tunnels', 'protect', 'sync', 'cloudflare', 'other'],
  fresult: ['ok', 'failed', 'partial'],
  frange: ['1h', '24h', '7d', '30d'],
}
type HubSearch = Partial<
  Record<(typeof SEARCH_KEYS)[number] | 'farea' | 'fresult' | 'frange', string>
>

export const Route = createFileRoute('/hubs/cloudflare')({
  validateSearch: (search: Record<string, unknown>): HubSearch => {
    const pick = (v: unknown) => (typeof v === 'string' && v ? v : undefined)
    const out: HubSearch = {}
    for (const key of SEARCH_KEYS) {
      const v = pick(search[key])
      if (v) out[key] = v
    }
    // Enumerated activity filters: unknown values are dropped, not carried.
    for (const [key, allowed] of Object.entries(ENUM_KEYS)) {
      const v = pick(search[key])
      if (v && allowed.includes(v)) out[key as keyof HubSearch] = v
    }
    return out
  },
  // Starts the page reads beside the lazy chunk so they do not wait on each other.
  loader: ({ context: { queryClient }, location }) => {
    void queryClient.prefetchQuery(cloudflareHubQueryOptions())
    void queryClient.prefetchQuery(grantsMeQueryOptions())
    const tab = new URLSearchParams(location.searchStr).get('tab')
    if (!tab || tab === 'overview') {
      void queryClient.prefetchQuery(overviewQueryOptions())
    }
  },
  component: CloudflareHubRoute,
})

function CloudflareHubRoute() {
  const { tab, zone, record, q, id } = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <CloudflareHubPage
      initialTab={tab}
      onTabChange={(next) =>
        void navigate({
          search: (prev) => ({ ...prev, tab: next }),
          replace: true,
        })
      }
      initialFocus={
        zone || record || q || id ? { zone, record, q, id } : undefined
      }
    />
  )
}

// ref: bf307cc3a346
