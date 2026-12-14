import { createFileRoute } from '@tanstack/react-router'
import { CloudflareHubPage } from '../../components/cloudflareHub/CloudflareHubPage'

const SEARCH_KEYS = ['tab', 'zone', 'record', 'q', 'id'] as const
type HubSearch = Partial<Record<(typeof SEARCH_KEYS)[number], string>>

export const Route = createFileRoute('/hubs/cloudflare')({
  validateSearch: (search: Record<string, unknown>): HubSearch => {
    const pick = (v: unknown) => (typeof v === 'string' && v ? v : undefined)
    const out: HubSearch = {}
    for (const key of SEARCH_KEYS) {
      const v = pick(search[key])
      if (v) out[key] = v
    }
    return out
  },
  component: CloudflareHubRoute,
})

function CloudflareHubRoute() {
  const { tab, zone, record, q, id } = Route.useSearch()
  return (
    <CloudflareHubPage
      initialTab={tab}
      initialFocus={
        zone || record || q || id ? { zone, record, q, id } : undefined
      }
    />
  )
}

// ref: bf307cc3a346
