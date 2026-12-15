import type { CloudflareTabGroup } from './tabRegistry'
import {
  CdnCacheGlassIcon,
  CertificateGlassIcon,
  DatabaseGlassIcon,
  DnsGlassIcon,
  GitCompareGlassIcon,
  GlobeGlassIcon,
  GlobeLockGlassIcon,
  KeyGlassIcon,
  LayoutDashboardGlassIcon,
  LockGlassIcon,
  NetworkGlassIcon,
  ZapGlassIcon,
  ServerlessFunctionGlassIcon,
  ShieldGlassIcon,
  TunnelGlassIcon,
  UserCheckGlassIcon,
  AuditLogGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'

export type TabGroupId = CloudflareTabGroup

type TabIcon = UiIcon

// Metadata lives here, keyed by tab id, so the registry stays untouched.
export const GROUP_ORDER: readonly TabGroupId[] = [
  'overview',
  'network',
  'edge',
  'access',
  'audit',
]

export const TAB_META: Readonly<
  Record<string, { icon: TabIcon; rank: number }>
> = {
  overview: { icon: LayoutDashboardGlassIcon, rank: 0 },
  dns: { icon: DnsGlassIcon, rank: 0 },
  zones: { icon: GlobeGlassIcon, rank: 1 },
  tunnels: { icon: TunnelGlassIcon, rank: 2 },
  certificates: { icon: CertificateGlassIcon, rank: 3 },
  workers: { icon: ServerlessFunctionGlassIcon, rank: 0 },
  cache: { icon: CdnCacheGlassIcon, rank: 1 },
  security: { icon: ShieldGlassIcon, rank: 2 },
  r2: { icon: DatabaseGlassIcon, rank: 3 },
  access: { icon: LockGlassIcon, rank: 0 },
  token: { icon: KeyGlassIcon, rank: 1 },
  grants: { icon: UserCheckGlassIcon, rank: 2 },
  registrar: { icon: GlobeLockGlassIcon, rank: 3 },
  drift: { icon: GitCompareGlassIcon, rank: 0 },
  activity: { icon: AuditLogGlassIcon, rank: 1 },
}

export const GROUP_ICON: Readonly<Record<TabGroupId, TabIcon>> = {
  overview: LayoutDashboardGlassIcon,
  network: NetworkGlassIcon,
  edge: ZapGlassIcon,
  access: LockGlassIcon,
  audit: AuditLogGlassIcon,
}

// Sorts inside a group by rank; unknown ids go last so a new tab is never hidden.
export function orderInGroup<T extends { id: string }>(
  tabs: readonly T[],
): T[] {
  return [...tabs].sort(
    (a, b) => (TAB_META[a.id]?.rank ?? 99) - (TAB_META[b.id]?.rank ?? 99),
  )
}
