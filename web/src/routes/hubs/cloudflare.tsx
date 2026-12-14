import { createFileRoute } from '@tanstack/react-router'
import { CloudflareHubPage } from '../../components/cloudflareHub/CloudflareHubPage'

export const Route = createFileRoute('/hubs/cloudflare')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { tab?: string; zone?: string; record?: string } => {
    const pick = (v: unknown) => (typeof v === 'string' && v ? v : undefined)
    const out: { tab?: string; zone?: string; record?: string } = {}
    const tab = pick(search.tab)
    const zone = pick(search.zone)
    const record = pick(search.record)
    if (tab) out.tab = tab
    if (zone) out.zone = zone
    if (record) out.record = record
    return out
  },
  component: CloudflareHubRoute,
})

function CloudflareHubRoute() {
  const { tab, zone, record } = Route.useSearch()
  return (
    <CloudflareHubPage
      initialTab={tab}
      initialFocus={zone || record ? { zone, record } : undefined}
    />
  )
}

// ref: bf307cc3a346
