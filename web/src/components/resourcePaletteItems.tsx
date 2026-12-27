import * as React from 'react'
import { useNavigate } from '@tanstack/react-router'
import {
  useQuery,
  useQueryClient,
  type QueryClient,
} from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { FileSearchGlassIcon } from '@thesvg/ui-react'
import {
  buildCatalog,
  resolveResources,
  type CatalogInput,
  type ResourceRef,
} from '../lib/paletteResources'
import { appKeys } from '../queries/apps'
import { usePinnedPages } from '../hooks/usePinnedPages'
import { isAppPagePath, pinnedFirst } from '../lib/appPins'
import { nodeKeys } from '../queries/nodes'
import { databaseKeys } from '../queries/databases'
import { domainKeys } from '../queries/domains'
import { certificatesKeys } from '../queries/certificates'
import { deploymentKeys } from '../queries/deployments'
import { stacksQueryOptions } from '../queries/stacks'
import { modelListQueryOptions } from '../queries/models'
import { dnsZonesQueryOptions } from '../queries/dns'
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
const MIN_FETCH_CHARS = 2
const LIST_STALE_MS = 60_000

const KIND_ICON_AS: Partial<Record<ResourceRef['kind'], string>> = {
  certificate: 'domain',
  stack: 'project',
  zone: 'domain',
}

// The search service does not index these, so their lists are read while typing.
function useUnindexedLists(active: boolean) {
  const options = {
    enabled: active,
    staleTime: LIST_STALE_MS,
    retry: false,
    refetchInterval: false,
  } as const
  const stacks = useQuery({ ...stacksQueryOptions(), ...options }).data
  const models = useQuery({ ...modelListQueryOptions(), ...options }).data
  const zones = useQuery({ ...dnsZonesQueryOptions(), ...options }).data?.zones
  return { stacks, models, zones }
}

function listOf<T>(rows: readonly T[] | undefined): readonly T[] {
  return Array.isArray(rows) ? (rows as readonly T[]) : []
}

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

function refHref(ref: ResourceRef): string {
  const path = ref.to.replace(/\$(\w+)/g, (_, k: string) =>
    encodeURIComponent(ref.params?.[k] ?? ''),
  )
  const query = new URLSearchParams(
    Object.entries(ref.search ?? {}).filter(([, v]) => v !== ''),
  ).toString()
  return query ? `${path}?${query}` : path
}

/** Resources that match the typed text, mostly from lists already in the query cache. */
export function useCachedResourceItems(
  query: string,
  navigateTo: (ref: ResourceRef) => void,
  enabled: boolean,
): PaletteItem[] {
  const qc = useQueryClient()
  const t = useUntypedNamespaceT('traces')
  const settingsT = useUntypedNamespaceT('settings')
  const { t: navT } = useTranslation()
  // A string, so the memo below keeps its identity between renders.
  const pinnedApps = usePinnedPages()
    .pinned.filter((p) => isAppPagePath(p.path))
    .map((p) => p.title)
    .join('\n')
  const { stacks, models, zones } = useUnindexedLists(
    enabled && query.trim().length >= MIN_FETCH_CHARS,
  )
  return React.useMemo<PaletteItem[]>(() => {
    if (!enabled || query.trim() === '') return []
    const input: CatalogInput = {
      apps: cachedRows(qc, appKeys.list()),
      nodes: cachedRows(qc, nodeKeys.list()),
      databases: cachedRows(qc, databaseKeys.list()),
      domains: cachedRows(qc, domainKeys.all),
      certificates: cachedRows(qc, certificatesKeys.all),
      deployments: cachedRows(qc, deploymentKeys.lists()),
      stacks: listOf(stacks),
      models: listOf(models),
      zones: listOf(zones),
    }
    const kindName: Partial<Record<ResourceRef['kind'], string>> = {
      stack: settingsT('nav.items.stacks.title'),
      model: navT('shell.nav.models'),
      zone: navT('shell.nav.dns'),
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
        subtitle: ref.context ?? kindName[ref.kind],
        group: 'Jump',
        icon: kindIcon(KIND_ICON_AS[ref.kind] ?? ref.kind),
        noHistory: true,
        destination: {
          label: ref.label,
          kind: ref.kind === 'certificate' ? 'domain' : ref.kind,
          href: refHref(ref),
          subtitle: ref.context ?? kindName[ref.kind],
        },
        run: () => navigateTo(ref),
      }),
    )
    const pins = new Set(pinnedApps.split('\n'))
    return [
      ...pinnedFirst(
        refItems,
        (item) =>
          item.destination.kind === 'app' && pins.has(item.destination.label),
      ),
      ...traceItems,
    ]
  }, [
    pinnedApps,
    qc,
    query,
    enabled,
    navigateTo,
    t,
    settingsT,
    navT,
    stacks,
    models,
    zones,
  ])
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
