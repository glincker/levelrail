import { lazy, type ComponentType, type LazyExoticComponent } from 'react'
import { findFeature } from '@/lib/cloudflareHub'
import type { CloudflareHub } from '../../queries/cloudflareHub'

// A DNS record to open: zone id plus record id.
export interface DnsFocus {
  zone?: string
  record?: string
  // Deep links from the app page: a host filter and a tunnel or access app id.
  q?: string
  id?: string
}

export interface CloudflareTabProps {
  hub: CloudflareHub
  canWrite: boolean
  onSelectTab?: (id: string, focus?: DnsFocus) => void
  focus?: DnsFocus
}

export type CloudflareTabGroup =
  'overview' | 'network' | 'edge' | 'access' | 'audit'

export interface CloudflareTab {
  id: string
  // Top-level strip pill this tab lives under.
  group: CloudflareTabGroup
  labelKey:
    | 'tabs.overview'
    | 'tabs.token'
    | 'tabs.dns'
    | 'tabs.tunnels'
    | 'tabs.r2'
    | 'tabs.access'
    | 'tabs.workers'
    | 'tabs.cache'
    | 'tabs.security'
    | 'tabs.zones'
    | 'tabs.certificates'
    | 'tabs.drift'
    | 'tabs.grants'
    | 'tabs.activity'
    | 'tabs.registrar'
  // Hidden, never a stub, until the tab can do something for this connection.
  available: (hub: CloudflareHub) => boolean
  // Shown to root only, decided from the grants endpoint (useGrantsMe).
  rootOnly?: boolean
  beta?: boolean
  Component: LazyExoticComponent<ComponentType<CloudflareTabProps>>
}

// To add a tab: one file under tabs/ (default export) plus one row here.
export const CLOUDFLARE_TABS: readonly CloudflareTab[] = [
  {
    id: 'overview',
    group: 'overview',
    labelKey: 'tabs.overview',
    available: () => true,
    Component: lazy(() => import('./tabs/OverviewTab')),
  },
  {
    id: 'token',
    group: 'access',
    labelKey: 'tabs.token',
    available: (hub) => hub.connected && hub.check !== undefined,
    Component: lazy(() => import('./tabs/TokenTab')),
  },
  {
    id: 'dns',
    group: 'network',
    labelKey: 'tabs.dns',
    available: (hub) => findFeature(hub.check, 'dns')?.enabled === true,
    Component: lazy(() => import('./tabs/DnsTab')),
  },
  {
    id: 'tunnels',
    group: 'network',
    labelKey: 'tabs.tunnels',
    available: (hub) => findFeature(hub.check, 'tunnels')?.enabled === true,
    Component: lazy(() => import('./tabs/TunnelsTab')),
  },
  {
    id: 'r2',
    group: 'edge',
    labelKey: 'tabs.r2',
    available: (hub) => hub.connected && hub.check?.valid === true,
    Component: lazy(() => import('./tabs/R2Tab')),
  },
  {
    id: 'access',
    group: 'access',
    labelKey: 'tabs.access',
    available: (hub) => hub.connected && hub.check?.valid === true,
    Component: lazy(() => import('./tabs/AccessTab')),
  },
  {
    id: 'workers',
    group: 'edge',
    labelKey: 'tabs.workers',
    available: (hub) => hub.connected && hub.check?.valid === true,
    Component: lazy(() => import('./tabs/WorkersTab')),
  },
  {
    id: 'cache',
    group: 'edge',
    labelKey: 'tabs.cache',
    available: (hub) => hub.connected && hub.check?.valid === true,
    Component: lazy(() => import('./tabs/CacheTab')),
  },
  {
    id: 'security',
    group: 'edge',
    labelKey: 'tabs.security',
    available: (hub) => hub.connected && hub.check?.valid === true,
    Component: lazy(() => import('./tabs/SecurityTab')),
  },
  {
    id: 'zones',
    group: 'network',
    labelKey: 'tabs.zones',
    available: (hub) => hub.connected && hub.check?.valid === true,
    Component: lazy(() => import('./tabs/ZonesTab')),
  },
  {
    id: 'certificates',
    group: 'network',
    labelKey: 'tabs.certificates',
    available: (hub) => hub.connected && hub.check?.valid === true,
    Component: lazy(() => import('./tabs/CertificatesTab')),
  },
  {
    id: 'drift',
    group: 'audit',
    labelKey: 'tabs.drift',
    available: (hub) => hub.connected && hub.check?.valid === true,
    Component: lazy(() => import('./tabs/DriftTab')),
  },
  {
    id: 'grants',
    group: 'access',
    labelKey: 'tabs.grants',
    available: (hub) => hub.connected && hub.check?.valid === true,
    Component: lazy(() => import('./tabs/GrantsTab')),
  },
  {
    id: 'activity',
    group: 'audit',
    labelKey: 'tabs.activity',
    available: (hub) => hub.connected && hub.check?.valid === true,
    Component: lazy(() => import('./tabs/ActivityTab')),
  },
  {
    id: 'registrar',
    group: 'access',
    labelKey: 'tabs.registrar',
    available: (hub) => hub.connected && hub.check?.valid === true,
    rootOnly: true,
    beta: true,
    Component: lazy(() => import('./tabs/RegistrarTab')),
  },
]

export function availableTabs(hub: CloudflareHub): CloudflareTab[] {
  return CLOUDFLARE_TABS.filter((tab) => tab.available(hub))
}

export const tabId = (id: string) => `cf-tab-${id}`
export const panelId = (id: string) => `cf-panel-${id}`

// ref: 7a70eaa172c7
