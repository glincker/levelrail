import { DOMAIN_TABS, type DomainTab } from './domainTabs'

export type DomainFix = 'renew' | 'dns'

// Tabs of the aggregated detail page; they share the ?tab= key with the policy page.
export const DETAIL_TABS = ['overview', 'dns', 'activity', 'settings'] as const
export type DetailTab = (typeof DETAIL_TABS)[number]

export interface DomainSearch {
  app: string
  tab?: DomainTab | DetailTab
  fix?: DomainFix
}

// Plain function rather than zod so validateSearch stays out of the eagerly loaded bundle.
export function validateDomainSearch(
  search: Record<string, unknown>,
): DomainSearch {
  const app = typeof search.app === 'string' ? search.app : ''
  const tab =
    DOMAIN_TABS.find((t) => t === search.tab) ??
    DETAIL_TABS.find((t) => t === search.tab)
  const fix =
    search.fix === 'renew' || search.fix === 'dns' ? search.fix : undefined
  return { app, ...(tab ? { tab } : {}), ...(fix ? { fix } : {}) }
}
