import type { DashboardTemplate } from '@/types/dashboards'
import { useClusters } from './clusters'
import { useCloudAccounts } from './cloudAccounts'

/** Data source names a pack may require, derived from what is connected right now. */
export function useConnectedSources(): Set<string> {
  const clusters = useClusters()
  const accounts = useCloudAccounts()
  const out = new Set<string>()
  if ((clusters.data?.length ?? 0) > 0) out.add('kubernetes')
  for (const a of accounts.data ?? []) out.add(a.provider)
  return out
}

/** Names of the sources a pack needs when none of its any-of list is connected; empty means usable. */
export function missingAnySources(
  requiresAny: readonly string[] | undefined,
  connected: ReadonlySet<string>,
): string[] {
  if (!requiresAny?.length || requiresAny.some((s) => connected.has(s))) {
    return []
  }
  return [...requiresAny]
}

/** The sources a pack needs that are not connected; empty means it can be used. */
export function missingSources(
  requires: readonly string[] | undefined,
  connected: ReadonlySet<string>,
): string[] {
  return (requires ?? []).filter((s) => !connected.has(s))
}

export const keyOf = (tpl: DashboardTemplate) => `pack:${tpl.key}`

/** The first source-bound pack whose sources are all connected and that was not dismissed. */
export function pickSuggestion(
  templates: readonly DashboardTemplate[],
  connected: ReadonlySet<string>,
  dismissed: (key: string) => boolean,
): DashboardTemplate | undefined {
  return templates.find(
    (tpl) =>
      ((tpl.requires?.length ?? 0) > 0 ||
        (tpl.requires_any?.length ?? 0) > 0) &&
      !tpl.needs_target &&
      missingSources(tpl.requires, connected).length === 0 &&
      missingAnySources(tpl.requires_any, connected).length === 0 &&
      !dismissed(keyOf(tpl)),
  )
}
