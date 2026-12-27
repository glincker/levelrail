import { useQueryClient, useSuspenseInfiniteQuery } from '@tanstack/react-query'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import {
  lazy,
  Suspense,
  useCallback,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import { useTranslation } from 'react-i18next'
import { PendingJoinTokensCard } from '../../components/nodes/PendingJoinTokensCard'
import { NodeVersionSkewCard } from './NodeVersionSkewCard'
import { UnsettledServersCard } from './ServerLifecycle'
import { NodeCertificatesCard } from './NodeCertificatesCard'
import {
  PlusGlassIcon,
  ServerGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { nodePagesQueryOptions } from '../../queries/nodes'
import { useFleetResourceUsage } from '../../queries/fleetResourceUsage'
import { NODE_LIST_GRID, RowSkeleton } from '../../components/NodeRow'
import { NodesTable } from '../../components/NodesTable'
import { BuildersSection } from '../builders/BuildersSection'
import {
  AddNodeWizard,
  type AddNodeWizardProps,
} from '../../components/AddNodeWizard'
import { BuildStrainSuggestion } from '../../components/BuildStrainSuggestion'
import { NodePoolsCard } from '../../components/nodes/NodePoolsCard'
import { NodeScaleInCard } from '../../components/nodes/NodeScaleInCard'
import { ZoneSpreadCard } from '../../components/nodes/ZoneSpreadCard'
import { ResilienceCard } from '../../components/nodes/ResilienceCard'
import { LazyNodeDomainsCard } from '../../components/nodes/LazyNodeOnboarding'
import { PageBanner } from '../PageBanner'
import { HelpLink } from '../HelpLink'
import { NODE_PROVIDER_REGISTRY } from '../../lib/nodeProviders/registry'
import { OrbitScene, type OrbitRiderKind } from './OrbitScene'
import { ConnectCompanion } from './ConnectCompanion'
import { LOCAL_NODE_ID, withLocalNodeRow } from './localNodeRow'
import { useNodeResources } from '../../queries/nodeResources'
import type { NodeResource } from '../../types/nodeDetail'
import type { NodeResourceUsage } from '../../types/fleetResourceUsage'
import { ListKeyboardHint } from '../ListKeyboardHint'
import { NodeListFilters } from './NodeListFilters'
import {
  filterNodes,
  NO_NODE_FILTER,
  type NodeListFilter,
} from './nodeListFilter'
import { useListKeyboard } from '../../hooks/useListKeyboard'
import { useIsRoot } from '../../hooks/useIsRoot'
import { DataTableCard } from '../../components/ui/data-table-card'
import { LoadMore } from '../../components/ui/load-more'

const PatchServersDialog = lazy(() => import('./PatchServersDialog'))
const NodesBulkDialog = lazy(() => import('./NodesBulkDialog'))

// Column labels match NODE_LIST_GRID so the header never drifts from the rows.
function ListHeader() {
  const { t } = useTranslation('nodes')
  return (
    <div
      className={`${NODE_LIST_GRID} sticky top-0 z-10 hidden border-b border-border bg-card px-4 py-2 text-xs font-medium text-muted-foreground lg:grid`}
    >
      <span aria-hidden="true" />
      <span>{t('list.name')}</span>
      <span>{t('list.address')}</span>
      <span>{t('list.usage')}</span>
      <span>{t('list.resources')}</span>
      <span>{t('list.agent')}</span>
      <span>{t('list.lastSeen')}</span>
      <span aria-hidden="true" />
    </div>
  )
}

const PAGE_WRAPPER =
  '@container mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)'

export type ServersNavTarget = '/clusters' | '/settings/node-providers'

type QuickAction = 'wizard' | 'builder' | 'clusters'

type WizardPreselect = AddNodeWizardProps['preselect']

interface QuickTile {
  id: 'ssh' | 'command' | 'cloud' | 'build' | 'kubernetes'
  brand: BrandIconName | null
  action: QuickAction
  preselect?: WizardPreselect
}

// Orbit riders that map to a wizard start; other brands just open step 1.
const RIDER_PRESELECT: Partial<Record<BrandIconName, WizardPreselect>> = {
  linux: 'ssh',
  debian: 'ssh',
  docker: 'custom',
  ...Object.fromEntries(NODE_PROVIDER_REGISTRY.map((e) => [e.brand, e.id])),
}

// Only flows that exist today: no macOS or Windows tile without a join path.
const QUICK_TILES: QuickTile[] = [
  { id: 'ssh', brand: 'linux', action: 'wizard', preselect: 'ssh' },
  { id: 'command', brand: null, action: 'wizard', preselect: 'custom' },
  { id: 'cloud', brand: 'hetzner', action: 'wizard' },
  { id: 'build', brand: 'docker', action: 'builder' },
  { id: 'kubernetes', brand: 'kubernetes', action: 'clusters' },
]

const FOCUS_HIGHLIGHT_MS = 3000

function EmptyHero({
  onAdd,
  onBuilder,
  onNavigate,
}: {
  onAdd: (preselect?: WizardPreselect) => void
  onBuilder: () => void
  onNavigate?: (to: ServersNavTarget) => void
}) {
  const { t } = useTranslation('nodes')
  const run = (action: QuickAction, preselect?: WizardPreselect) => {
    if (action === 'wizard') onAdd(preselect)
    else if (action === 'builder') onBuilder()
    else onNavigate?.('/clusters')
  }
  const pick = (kind: OrbitRiderKind, brand: BrandIconName) => {
    if (kind === 'cluster') run('clusters')
    else if (kind === 'builder') run('builder')
    else run('wizard', RIDER_PRESELECT[brand])
  }
  return (
    <section className="@container">
      <div className="grid grid-cols-[minmax(0,1fr)] items-center gap-6 @3xl:grid-cols-[minmax(0,3fr)_minmax(0,2fr)] @3xl:gap-10">
        <div className="flex min-w-0 flex-col gap-4">
          <OrbitScene onPick={pick} className="max-w-70 @3xl:max-w-xl" />
          <ul
            aria-label={t('empty.tilesLabel')}
            className="flex flex-wrap justify-center gap-2"
          >
            {QUICK_TILES.map((tile) => (
              <li key={tile.id}>
                <button
                  type="button"
                  onClick={() => run(tile.action, tile.preselect)}
                  className="flex items-center gap-2 rounded-full bg-card py-1 pr-3 pl-1 text-sm text-foreground shadow-(--glinr-elev-1) transition-shadow hover:shadow-(--glinr-elev-2) focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none motion-reduce:transition-none"
                >
                  <span className="flex size-7 items-center justify-center rounded-full bg-muted">
                    {tile.brand ? (
                      <BrandIcon name={tile.brand} className="size-4" />
                    ) : (
                      <TerminalGlassIcon
                        className="size-4"
                        aria-hidden="true"
                      />
                    )}
                  </span>
                  {t(`empty.tile.${tile.id}`)}
                </button>
              </li>
            ))}
          </ul>
        </div>
        <div className="flex min-w-0 flex-col items-start gap-3">
          <h2 className="text-2xl font-semibold text-foreground">
            {t('empty.title')}
          </h2>
          <p className="max-w-prose text-sm text-muted-foreground">
            {t('empty.body')}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button aria-haspopup="dialog" onClick={() => onAdd()}>
              {t('empty.add')}
            </Button>
            <Button
              variant="outline"
              onClick={() => onNavigate?.('/settings/node-providers')}
            >
              {t('empty.cloudLink')}
            </Button>
          </div>
        </div>
      </div>
    </section>
  )
}

// Hero while this server is the only node, so the primary action is Add server.
export function NodeListView({
  nodes,
  total,
  usageByNodeId,
  counts,
  footer,
  autoAdd = false,
  focusId,
  onParamsConsumed,
  onNavigate,
  filter: controlledFilter,
  onFilterChange,
}: {
  // The page keeps the filter in the URL; standalone uses keep it local.
  filter?: NodeListFilter
  onFilterChange?: (next: NodeListFilter) => void
  nodes: NodeResource[]
  total: number
  usageByNodeId: ReadonlyMap<string, NodeResourceUsage>
  counts: ReadonlyMap<string, number>
  footer?: ReactNode
  autoAdd?: boolean
  focusId?: string
  onParamsConsumed?: () => void
  onNavigate?: (to: ServersNavTarget) => void
}) {
  const { t } = useTranslation(['nodes', 'nodeSkew'])
  const solo = nodes.every((n) => n.is_local)
  const {
    setContainer: setListContainer,
    hintOpen,
    closeHint,
  } = useListKeyboard<HTMLDivElement>()
  const [wizard, setWizard] = useState<{
    open: boolean
    preselect?: WizardPreselect
  }>({ open: false })
  const openWizard = useCallback((preselect?: WizardPreselect) => {
    setWizard({ open: true, preselect })
  }, [])
  const { t: tPatch } = useTranslation('nodePatch')
  const { t: tInventory } = useTranslation('nodeInventory')
  const { t: tAssets } = useTranslation('assetRecords')
  const [patching, setPatching] = useState(false)
  const [bulkOpen, setBulkOpen] = useState(false)
  const isRoot = useIsRoot()
  const [builderOpen, setBuilderOpen] = useState(false)
  const openBuilder = useCallback(() => {
    setBuilderOpen(true)
  }, [])

  // Lets the closing wizard release focus before the builder dialog opens.
  const deferBuilder = useCallback(() => {
    window.setTimeout(openBuilder, 0)
  }, [openBuilder])

  useEffect(() => {
    if (!autoAdd) return
    // Deferred so the open does not set state synchronously inside the effect.
    queueMicrotask(() => openWizard())
    onParamsConsumed?.()
  }, [autoAdd, openWizard, onParamsConsumed])

  // The param is consumed right away; this state keeps the row marked for a while after.
  const [focusedId, setFocusedId] = useState<string | undefined>()
  const [seenFocus, setSeenFocus] = useState<string | undefined>()
  // A cold load takes the id only once its row exists, so scroll and highlight follow the rows.
  if (!focusId && seenFocus) {
    setSeenFocus(undefined)
  } else if (
    focusId &&
    focusId !== seenFocus &&
    nodes.some((n) => n.id === focusId)
  ) {
    setSeenFocus(focusId)
    setFocusedId(focusId)
  }
  const pickRider = (kind: OrbitRiderKind, brand: BrandIconName) => {
    if (kind === 'cluster') onNavigate?.('/clusters')
    else if (kind === 'builder') openBuilder()
    else openWizard(RIDER_PRESELECT[brand])
  }
  const showCompanion = solo && nodes.length > 0
  const [localFilter, setLocalFilter] = useState(NO_NODE_FILTER)
  const filter = controlledFilter ?? localFilter
  const setFilter = onFilterChange ?? setLocalFilter
  const { t: tShared } = useTranslation('uiShared')
  const shown = filterNodes(nodes, filter)
  const filteredOut = nodes.length > 0 && shown.length === 0

  useEffect(() => {
    if (!focusedId) return
    const timer = window.setTimeout(() => {
      setFocusedId(undefined)
    }, FOCUS_HIGHLIGHT_MS)
    return () => window.clearTimeout(timer)
  }, [focusedId])

  useEffect(() => {
    // Consumed once the row exists, or once the list has loaded without it.
    if (focusId && nodes.length > 0) onParamsConsumed?.()
  }, [focusId, nodes, onParamsConsumed])

  return (
    <div className={PAGE_WRAPPER}>
      <div>
        <PageBanner
          icon={<ServerGlassIcon size="1.4em" />}
          titleKey="nodes:list.title"
          descriptionKey={
            solo ? 'nodes:banner.description' : 'nodes:list.description'
          }
          action={
            <>
              {nodes.length > 0 && !solo ? (
                <span className="text-sm text-muted-foreground">
                  {t('list.count', { count: total })}
                </span>
              ) : null}
              <HelpLink path="/multi-node" label={t('list.help')} />
              {isRoot ? (
                <Button
                  size="sm"
                  variant="ghost"
                  render={<Link to="/nodes/assets" />}
                >
                  {tAssets('list.title')}
                </Button>
              ) : null}
              {isRoot && nodes.length > 1 ? (
                <Button
                  size="sm"
                  variant="ghost"
                  render={<Link to="/nodes/inventory" />}
                >
                  {tInventory('title')}
                </Button>
              ) : null}
              {isRoot && nodes.length > 1 ? (
                <Button
                  size="sm"
                  variant="outline"
                  aria-haspopup="dialog"
                  onClick={() => setPatching(true)}
                >
                  {tPatch('batch.open')}
                </Button>
              ) : null}
              {isRoot && nodes.length > 1 ? (
                <Button
                  size="sm"
                  variant="outline"
                  aria-haspopup="dialog"
                  onClick={() => setBulkOpen(true)}
                >
                  {t('bulk.open')}
                </Button>
              ) : null}
              <Button
                size="sm"
                aria-haspopup="dialog"
                onClick={() => openWizard()}
              >
                <PlusGlassIcon size="1.4em" />
                {t('list.addServer')}
              </Button>
            </>
          }
          size="compact"
        />
      </div>
      <UnsettledServersCard />
      {nodes.length === 0 ? (
        <EmptyHero
          onAdd={openWizard}
          onBuilder={openBuilder}
          onNavigate={onNavigate}
        />
      ) : null}
      {nodes.length > 0 ? (
        <div className="@container flex flex-col gap-(--glinr-page-gap)">
          <div
            className={
              showCompanion
                ? 'grid grid-cols-[minmax(0,1fr)] items-stretch gap-(--glinr-page-gap) @5xl:grid-cols-[minmax(0,1fr)_22rem]'
                : 'flex flex-col gap-(--glinr-page-gap)'
            }
          >
            <div className="flex min-w-0 flex-col">
              <ListKeyboardHint open={hintOpen} onClose={closeHint} />
              {nodes.length > 1 ? (
                <NodeListFilters
                  nodes={nodes}
                  value={filter}
                  onChange={setFilter}
                />
              ) : null}
              {filteredOut ? (
                <div className="flex flex-wrap items-center gap-2 pb-2">
                  <p role="status" className="text-sm text-muted-foreground">
                    {t('filter.noMatch')}
                  </p>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      setFilter(NO_NODE_FILTER)
                    }}
                  >
                    {tShared('filterChips.clearAll')}
                  </Button>
                </div>
              ) : null}
              <div
                ref={setListContainer}
                className="flex min-w-0 flex-1 flex-col"
              >
                {filteredOut ? null : (
                  <NodesTable
                    nodes={shown}
                    usageByNodeId={usageByNodeId}
                    counts={counts}
                    focusedId={focusedId}
                    onAdd={solo ? undefined : () => openWizard()}
                  />
                )}
              </div>
              {footer}
            </div>
            {showCompanion ? (
              <ConnectCompanion
                onAdd={() => openWizard()}
                onCloud={() => onNavigate?.('/settings/node-providers')}
                onPick={pickRider}
              />
            ) : null}
          </div>
        </div>
      ) : null}
      <div className="grid grid-cols-[minmax(0,1fr)] items-stretch gap-(--glinr-page-gap) @5xl:grid-cols-2 @5xl:[&>:only-child]:col-span-2 [&>*]:min-w-0">
        <BuildersSection
          addOpen={builderOpen}
          onAddOpenChange={setBuilderOpen}
        />
        <NodeCertificatesCard hasRemote={!solo} />
      </div>
      <PendingJoinTokensCard />
      <NodeVersionSkewCard />
      <BuildStrainSuggestion nodes={nodes} />
      {nodes.length > 0 && !solo ? <NodePoolsCard /> : null}
      {nodes.length > 0 && !solo ? <NodeScaleInCard /> : null}
      <ZoneSpreadCard />
      <LazyNodeDomainsCard />
      <ResilienceCard />
      {patching ? (
        <Suspense fallback={null}>
          <PatchServersDialog
            nodes={nodes}
            onClose={() => setPatching(false)}
          />
        </Suspense>
      ) : null}
      {bulkOpen ? (
        <Suspense fallback={null}>
          <NodesBulkDialog
            nodes={nodes.filter((n) => !n.synthetic)}
            onClose={() => setBulkOpen(false)}
          />
        </Suspense>
      ) : null}
      <AddNodeWizard
        open={wizard.open}
        onOpenChange={(open) => setWizard((w) => ({ ...w, open }))}
        preselect={wizard.preselect}
        highlight
        onBuildMachine={deferBuilder}
      />
    </div>
  )
}

export function NodeListPage() {
  const navigate = useNavigate()
  const search = useSearch({ from: '/nodes/' })
  const clearParams = useCallback(() => {
    void navigate({
      to: '/nodes',
      search: (prev) => ({ ...prev, add: undefined, focus: undefined }),
      replace: true,
    })
  }, [navigate])
  const goTo = useCallback(
    (to: ServersNavTarget) => {
      void navigate({ to })
    },
    [navigate],
  )
  const pages = useSuspenseInfiniteQuery(nodePagesQueryOptions())
  const listed = useMemo(
    () => pages.data.pages.flatMap((p) => p.items),
    [pages.data],
  )
  const total = pages.data.pages.at(-1)?.total ?? listed.length
  // Plain query: a 501 (telemetry not configured) is a real state, and the
  // list must render either way with the usage cells falling back to "-".
  const { data: usage, isPending: usagePending } = useFleetResourceUsage()
  const nodes = useMemo(
    () => withLocalNodeRow(listed, usage?.nodes ?? []),
    [listed, usage],
  )
  // The built-in host has no node row to carry a resource_count.
  const builtIn = nodes.some((n) => n.synthetic)
  const hosted = useNodeResources(LOCAL_NODE_ID, builtIn)
  // With mesh off the host row only exists once usage resolves; wait instead of flashing the empty scene.
  if (listed.length === 0 && usagePending) return <NodeListPending />
  const usageByNodeId = new Map((usage?.nodes ?? []).map((n) => [n.node_id, n]))
  const counts = new Map(
    nodes.flatMap((n) => {
      const count = n.synthetic
        ? hosted.data?.resources.length
        : (n.resource_count ?? 0)
      return count === undefined ? [] : [[n.id, count] as const]
    }),
  )
  return (
    <NodeListView
      nodes={nodes}
      total={total}
      usageByNodeId={usageByNodeId}
      counts={counts}
      filter={{ query: search.q ?? '', state: search.state ?? null }}
      onFilterChange={(next) => {
        void navigate({
          to: '/nodes',
          search: (prev) => ({
            ...prev,
            q: next.query || undefined,
            state: next.state ?? undefined,
          }),
          replace: true,
        })
      }}
      autoAdd={search.add === 1}
      focusId={search.focus}
      onParamsConsumed={clearParams}
      onNavigate={goTo}
      footer={
        <LoadMore
          loaded={listed.length}
          total={total}
          loading={pages.isFetchingNextPage}
          onLoadMore={() => {
            void pages.fetchNextPage()
          }}
        />
      }
    />
  )
}

export function NodeListPending() {
  const { t } = useTranslation('nodes')
  // The companion slot is reserved only when the cached list was a lone local server.
  const cached = useQueryClient().getQueryData(nodePagesQueryOptions().queryKey)
  const cachedNodes = cached?.pages.flatMap((p) => p.items) ?? []
  const likelySolo =
    cachedNodes.length > 0 && cachedNodes.every((n) => n.is_local)
  return (
    <div className={PAGE_WRAPPER}>
      <PageBanner
        icon={<ServerGlassIcon size="1.4em" />}
        titleKey="nodes:list.title"
        descriptionKey="nodes:banner.description"
        size="compact"
      />
      <div
        className={
          likelySolo
            ? 'grid grid-cols-[minmax(0,1fr)] items-stretch gap-(--glinr-page-gap) @5xl:grid-cols-[minmax(0,1fr)_22rem]'
            : undefined
        }
      >
        <DataTableCard title={t('list.cardTitle')}>
          <ListHeader />
          <RowSkeleton />
        </DataTableCard>
        {likelySolo ? (
          <div
            aria-hidden="true"
            className="hidden rounded-(--glinr-radius-card) bg-muted/30 @5xl:block"
          />
        ) : null}
      </div>
    </div>
  )
}
