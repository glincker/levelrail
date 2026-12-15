import type { RouteEntry } from '../commandPaletteData'
import { CLOUDFLARE_TABS } from './tabRegistry'
import { TAB_META } from './tabGroups'

// One palette row per hub tab, opening /hubs/cloudflare on that tab.
export function cloudflareTabEntries(): RouteEntry[] {
  return CLOUDFLARE_TABS.map((tab) => {
    const Icon = TAB_META[tab.id]?.icon
    return {
      key: `nav-hubs-cloudflare-${tab.id}`,
      label: `Cloudflare: ${LABELS[tab.id] ?? tab.id}`,
      group: 'Navigate',
      icon: Icon ? <Icon size="1.4em" /> : null,
      to: '/hubs/cloudflare',
      search: { tab: tab.id },
      keywords: 'cloudflare hub tab',
    }
  })
}

const LABELS: Readonly<Record<string, string>> = {
  overview: 'Overview',
  token: 'Token',
  dns: 'DNS',
  tunnels: 'Tunnels',
  r2: 'R2',
  access: 'Access',
  workers: 'Workers and Pages',
  cache: 'Cache and Analytics',
  security: 'Security',
  zones: 'Zones',
  certificates: 'Certificates',
  drift: 'Drift',
  grants: 'Grants',
  activity: 'Activity',
  registrar: 'Registrar',
}
