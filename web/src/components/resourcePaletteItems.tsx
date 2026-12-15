import * as React from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useQueryClient, type QueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { FileSearchGlassIcon } from '@thesvg/ui-react'
import {
  buildCatalog,
  resolveResources,
  type CatalogInput,
  type ResourceRef,
} from '../lib/paletteResources'
import { appKeys } from '../queries/apps'
import { nodeKeys } from '../queries/nodes'
import { databaseKeys } from '../queries/databases'
import { domainKeys } from '../queries/domains'
import { certificatesKeys } from '../queries/certificates'
import { deploymentKeys } from '../queries/deployments'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { kindIcon } from './paletteHitItems'
import type { PaletteItem } from './commandPaletteData'

// Resources, tags and saved views come from the unified search service; only the explorer entry point is static.
export function useResourcePaletteItems(): PaletteItem[] {
  const { t } = useTranslation('resources')
  const navigate = useNavigate()
  return React.useMemo<PaletteItem[]>(
    () => [
      {
        key: 'action-resource-explorer',
        label: t('palette.open'),
        keywords: t('palette.openKeywords'),
        group: 'Actions',
        icon: <FileSearchGlassIcon size="1.4em" />,
        run: () => void navigate({ to: '/resources' }),
      },
    ],
    [navigate, t],
  )
}

const MAX_JUMP = 4

// Rows of every cached list under a key, whether plain arrays or infinite pages.
function cachedRows<T>(qc: QueryClient, queryKey: readonly unknown[]): T[] {
  const rows: T[] = []
  for (const [, data] of qc.getQueriesData<unknown>({ queryKey })) {
    if (Array.isArray(data)) {
      rows.push(...(data as T[]))
    } else if (data && typeof data === 'object' && 'pages' in data) {
      const pages = data.pages
      if (!Array.isArray(pages)) continue
      for (const page of pages as Array<{ items?: T[] }>) {
        rows.push(...(page.items ?? []))
      }
    }
  }
  return rows
}

/** Resources that match the typed text, read only from lists already in the query cache. */
export function useCachedResourceItems(
  query: string,
  navigateTo: (ref: ResourceRef) => void,
  enabled: boolean,
): PaletteItem[] {
  const qc = useQueryClient()
  const t = useUntypedNamespaceT('traces')
  return React.useMemo<PaletteItem[]>(() => {
    if (!enabled || query.trim() === '') return []
    const input: CatalogInput = {
      apps: cachedRows(qc, appKeys.list()),
      nodes: cachedRows(qc, nodeKeys.list()),
      databases: cachedRows(qc, databaseKeys.list()),
      domains: cachedRows(qc, domainKeys.all),
      certificates: cachedRows(qc, certificatesKeys.all),
      deployments: cachedRows(qc, deploymentKeys.lists()),
    }
    const traceItems = traceJumpItems(
      query,
      input.apps ?? [],
      t('palette.keywords'),
      (name) => t('palette.item', { app: name }),
      navigateTo,
    )
    const refItems = resolveResources(query, buildCatalog(input), MAX_JUMP).map(
      (ref) => ({
        key: `jump-${ref.kind}-${ref.label}`,
        label: ref.kind === 'domain' ? `Domain: ${ref.label}` : ref.label,
        subtitle: ref.context,
        group: 'Jump',
        icon: kindIcon(ref.kind === 'certificate' ? 'domain' : ref.kind),
        noHistory: true,
        run: () => navigateTo(ref),
      }),
    )
    return [...refItems, ...traceItems]
  }, [qc, query, enabled, navigateTo, t])
}

// "traces" in the query offers each matching app's Traces tab.
function traceJumpItems(
  query: string,
  apps: ReadonlyArray<{ name: string }>,
  keywords: string,
  label: (app: string) => string,
  navigateTo: (ref: ResourceRef) => void,
): PaletteItem[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  const wanted = keywords
    .toLowerCase()
    .split(',')
    .map((k) => k.trim())
  const rest = words.filter(
    (w) => !wanted.some((k) => k.startsWith(w) && w.length > 2),
  )
  if (rest.length === words.length) return []
  return apps
    .filter((a) => rest.every((w) => a.name.toLowerCase().includes(w)))
    .slice(0, MAX_JUMP)
    .map((a) => ({
      key: `jump-traces-${a.name}`,
      label: label(a.name),
      group: 'Jump',
      icon: kindIcon('app'),
      noHistory: true,
      run: () =>
        navigateTo({
          kind: 'app',
          label: a.name,
          to: '/apps/$name/traces',
          params: { name: a.name },
        }),
    }))
}
