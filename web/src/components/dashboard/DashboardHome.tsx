import { Suspense, lazy, useEffect, useState, type ReactNode } from 'react'
import { ChevronDownGlassIcon, ChevronRightGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import type { AppListEntry } from '../../types/appDetail'
import type { AppsSummary } from '../../queries/appPages'
import { anyAppsQueryOptions } from '../../queries/appPages'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useBackupReadiness } from '../../queries/backupReadiness'
import { useDashboardLayout } from '../../hooks/useDashboardLayout'
import { HALF_WIDTH, type WidgetId } from '../../lib/dashboardLayout'
import { useRefocus } from '../../hooks/useRefocus'
import { Button } from '@/components/ui/button'
import { DialogTitle } from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import { SkeletonLine, SkeletonTile } from '@/components/kit'
import { cn } from '@/lib/utils'
import { DashboardHero } from './DashboardHero'
import { FleetKpis } from './FleetKpis'
import { ModeCard } from '../mode/ModeCard'
import { NextSteps } from './NextSteps'
import { RecentActivity } from './RecentActivity'
import { SinceLastVisitCard } from './SinceLastVisitCard'
import { readLastHomeVisit, writeLastHomeVisit } from '../../lib/lastHomeVisit'
import { AppsPanel } from './AppsPanel'
import { PhoneStatusList } from './PhoneStatusList'
import { CopyRetryDialog } from './CopyRetryDialog'
import { UpdateCard } from './UpdateCard'
import { WidgetFrame } from './WidgetFrame'
import { ResourcesSection } from './ResourcesSection'
import { RecommendationsLine } from './RecommendationsLine'
import { ResourceAdvisorTile } from '../resourceAdvisor/ResourceAdvisorTile'
import { DashboardViews } from './DashboardViews'
import { useEnvironmentScope } from '../../lib/environmentScope'

const BringExistingCard = lazy(() =>
  import('./BringExistingCard').then((m) => ({ default: m.BringExistingCard })),
)
const QuickstartCard = lazy(() => import('./QuickstartCard'))
const SleepSummaryCard = lazy(() => import('./SleepSummaryCard'))
const RecoveryCard = lazy(() => import('./RecoveryCard'))
const FleetHealthSwimlane = lazy(
  () => import('../fleetHealth/FleetHealthSwimlane'),
)

const FirstDeploy = lazy(() =>
  import('../getStarted/FirstDeploy').then((m) => ({
    default: m.FirstDeploy,
  })),
)

const FirstRunStripLive = lazy(() =>
  import('../getStarted/FirstRunStripLive').then((m) => ({
    default: m.FirstRunStripLive,
  })),
)

const DashboardNotices = lazy(() =>
  import('../notices/DashboardNotices').then((m) => ({
    default: m.DashboardNotices,
  })),
)

const WhatsNewCard = lazy(() =>
  import('../notices/WhatsNewCard').then((m) => ({ default: m.WhatsNewCard })),
)

const UsageDetailsBody = lazy(() =>
  import('./UsageDetailsBody').then((m) => ({ default: m.UsageDetailsBody })),
)

const RecentAlertsCard = lazy(() =>
  import('../RecentAlertsCard').then((m) => ({ default: m.RecentAlertsCard })),
)

// Moves the second half-width id right after the first so both land in one row.
function pairHalves(ids: readonly WidgetId[]): WidgetId[] {
  const [first, second] = ids.filter((id) => HALF_WIDTH.includes(id))
  if (first === undefined || second === undefined) return [...ids]
  const rest = ids.filter((id) => id !== second)
  rest.splice(rest.indexOf(first) + 1, 0, second)
  return rest
}

// Cards that may share a balanced two column run on wide boards. Resources stays full width: as one
// tall block it left a blank column under it and squeezed its server cards.
const PACKABLE: readonly WidgetId[] = [
  'attention',
  'activity',
  'sleep',
  'advisor',
  'alerts',
  'apps',
]

type Segment = { packed: boolean; ids: WidgetId[] }

// Consecutive packable cards form one run so the browser balances columns by height.
function segments(ids: readonly WidgetId[]): Segment[] {
  const out: Segment[] = []
  for (const id of ids) {
    const packed = PACKABLE.includes(id)
    const last = out[out.length - 1]
    if (packed && last?.packed) last.ids.push(id)
    else out.push({ packed, ids: [id] })
  }
  return out
}

function UsageDetails() {
  const { t } = useTranslation('dashboard')
  const [open, setOpen] = useState(false)
  // The body opens in a dialog so expanding never pushes the board down.
  return (
    <section aria-label={t('usageDetails.title')}>
      <button
        type="button"
        aria-haspopup="dialog"
        onClick={() => {
          setOpen(true)
        }}
        className="flex items-center gap-1.5 text-sm font-semibold text-foreground max-sm:-my-1.5 max-sm:min-h-8"
      >
        {t('usageDetails.title')}
        <ChevronRightGlassIcon aria-hidden="true" className="size-5" />
      </button>
      <ModalShell open={open} onOpenChange={setOpen} size="lg" focusBody>
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>{t('usageDetails.title')}</DialogTitle>
          </ModalHeader>
          <Suspense fallback={<Skeleton className="h-40 w-full" />}>
            <UsageDetailsBody />
          </Suspense>
        </div>
      </ModalShell>
    </section>
  )
}

// No apps yet, but databases can already hold data worth recovering.
function FirstRunRecovery() {
  const total = useBackupReadiness().data?.summary.total ?? 0
  if (total === 0) return null
  return (
    <Suspense fallback={null}>
      <RecoveryCard />
    </Suspense>
  )
}

type PendingShape = 'tiles' | 'list'

// Shaped like the section it stands in for so the page does not jump when data lands.
function SectionPending({
  shape,
  className,
}: {
  shape: PendingShape
  className?: string
}) {
  return (
    <div aria-busy="true" className={className}>
      {shape === 'tiles' ? (
        <div className="@container">
          <div className="grid grid-cols-2 gap-2 @3xl:grid-cols-4">
            {Array.from({ length: 4 }, (_, i) => (
              <Skeleton key={i} className="h-15 rounded-xl" />
            ))}
          </div>
        </div>
      ) : (
        <div className="space-y-2">
          <SkeletonLine width={160} className="h-4" />
          <SkeletonTile className="h-20" />
        </div>
      )}
    </div>
  )
}

function StartView({
  sample,
  editing,
  onEditingDone,
  onShown,
}: {
  sample?: AppListEntry[]
  editing: boolean
  onEditingDone: () => void
  /** Tells the hero whether the cards it can rearrange are on screen. */
  onShown: (shown: boolean) => void
}) {
  const { t } = useTranslation('dashboard')
  useEffect(() => {
    onShown(true)
    return () => {
      onShown(false)
    }
  }, [onShown])
  const { cards, move, place, reset } = useDashboardLayout()
  const refocus = useRefocus()
  const [moreOpen, setMoreOpen] = useState(false)
  useEnvironmentScope()
  const [lastVisit] = useState(readLastHomeVisit)
  useEffect(() => {
    writeLastHomeVisit()
  }, [])

  const widgets: Record<WidgetId, ReactNode> = {
    attention: <NextSteps />,
    apps: (
      <>
        <PhoneStatusList />
        <div className="max-md:hidden">
          <AppsPanel />
        </div>
      </>
    ),
    activity: sample ? (
      <RecentActivity sample={sample} since={lastVisit} />
    ) : (
      <SectionPending shape="list" />
    ),
    fleet: sample ? (
      <FleetKpis sample={sample} />
    ) : (
      <SectionPending shape="tiles" />
    ),
    sleep: (
      <Suspense fallback={null}>
        <SleepSummaryCard />
      </Suspense>
    ),
    resources: <ResourcesSection />,
    advisor: <ResourceAdvisorTile />,
    alerts: (
      <Suspense fallback={null}>
        <RecentAlertsCard />
      </Suspense>
    ),
    usage: <UsageDetails />,
  }
  const placeCard = (id: WidgetId, to: Parameters<typeof place>[1]) => {
    place(id, to)
    if (to === 'more') setMoreOpen(true)
    refocus(`[data-place="${id}"]`)
  }
  const grid = (source: readonly WidgetId[], movable: boolean, offset = 0) => {
    // Outside edit mode the second half card moves next to the first so they share a row;
    // editing keeps stored order so indexes match what move() acts on.
    const ids = editing ? source : pairHalves(source)
    const frame = (id: WidgetId, index: number) => (
      <WidgetFrame
        id={id}
        index={index + offset}
        total={offset + ids.length}
        editing={editing}
        onMove={movable ? move : undefined}
        onPlace={placeCard}
      >
        {widgets[id]}
      </WidgetFrame>
    )
    if (editing) {
      return (
        <div className="@container">
          <div className="grid items-start gap-4 @4xl:grid-cols-2">
            {ids.map((id, index) => (
              <div
                key={id}
                className={cn(
                  'min-w-0 space-y-2 empty:hidden',
                  HALF_WIDTH.includes(id) ? '' : '@4xl:col-span-2',
                )}
              >
                {frame(id, index)}
              </div>
            ))}
          </div>
        </div>
      )
    }
    let cursor = 0
    return (
      <div className="@container flex flex-col gap-4">
        {segments(ids).map((seg) => {
          const start = cursor
          cursor += seg.ids.length
          return (
            <div
              key={seg.ids.join('-')}
              data-segment={seg.packed ? 'packed' : 'single'}
              className={cn(
                'not-has-[>*:not(:empty)]:hidden',
                // Card padding with a negative lead: column breaks drop margins, and hidden cards add no gap.
                seg.packed &&
                  'flex flex-col gap-4 @4xl:-mt-4 @4xl:block @4xl:gap-x-4',
                seg.packed &&
                  seg.ids.length > 1 &&
                  '@4xl:columns-2 @4xl:has-[[data-quiet]]:columns-1',
              )}
            >
              {seg.ids.map((id, i) => (
                <div
                  key={id}
                  className={cn(
                    'min-w-0 space-y-2 empty:hidden',
                    seg.packed && '@4xl:break-inside-avoid @4xl:pt-4',
                    // Full width, so balancing leaves no hole under the shorter first column.
                    seg.packed && id === 'apps' && '@4xl:[column-span:all]',
                  )}
                >
                  {frame(id, start + i)}
                </div>
              ))}
            </div>
          )
        })}
      </div>
    )
  }

  // KPIs sit first when the fleet card leads, so numbers show before any notice.
  const lead = cards.primary[0] === 'fleet' ? (['fleet'] as const) : []
  const rest = cards.primary.slice(lead.length)

  return (
    <div className="flex flex-col gap-(--glinr-page-gap)">
      {editing ? (
        <div className="flex items-center justify-end gap-2">
          <Button size="sm" variant="ghost" onClick={reset}>
            {t('customize.reset')}
          </Button>
          <Button size="sm" onClick={onEditingDone}>
            {t('customize.done')}
          </Button>
        </div>
      ) : null}
      {lead.length > 0 ? grid(lead, true) : null}
      <div className="flex flex-col gap-2 empty:hidden">
        <Suspense fallback={null}>
          <WhatsNewCard />
        </Suspense>
        <Suspense fallback={null}>
          <BringExistingCard />
        </Suspense>
        <UpdateCard />
        <SinceLastVisitCard since={lastVisit} />
      </div>
      {grid(rest, true, lead.length)}
      <Suspense fallback={null}>
        <FleetHealthSwimlane />
      </Suspense>
      <RecommendationsLine showSetup={false} />
      {editing && cards.hidden.length > 0 ? (
        <div className="flex flex-wrap gap-2">
          {cards.hidden.map((id) => (
            <Button
              key={id}
              size="sm"
              variant="outline"
              data-place={id}
              onClick={() => {
                placeCard(id, 'primary')
              }}
            >
              {t('customize.show', { name: t(`widgets.${id}`) })}
            </Button>
          ))}
        </div>
      ) : null}
      {cards.more.length > 0 ? (
        <section className="space-y-3">
          <button
            type="button"
            aria-expanded={moreOpen}
            onClick={() => {
              setMoreOpen((v) => !v)
            }}
            className="flex items-center gap-1.5 text-sm font-semibold text-foreground pointer-coarse:min-h-10"
          >
            {t('customize.moreCards', { count: cards.more.length })}
            <ChevronDownGlassIcon
              aria-hidden="true"
              className={cn(
                'size-5 transition-transform duration-200 motion-reduce:transition-none',
                moreOpen && 'rotate-180',
              )}
            />
          </button>
          {moreOpen ? grid(cards.more, false) : null}
        </section>
      ) : null}
      <CopyRetryDialog />
    </div>
  )
}

export function DashboardHome({
  summary,
  sample,
  board,
  onTabChange,
}: {
  summary?: AppsSummary
  sample?: AppListEntry[]
  board?: string
  onTabChange?: (next: string, previous: string) => void
}) {
  const isRoot = useIsRoot()
  const anyApps = useQuery(anyAppsQueryOptions())
  const [deployStarted, setDeployStarted] = useState(false)
  const [firstRunDone, setFirstRunDone] = useState(false)
  const [startShown, setStartShown] = useState(false)
  const [editing, setEditing] = useState(false)
  const total = summary?.total ?? 0
  const hasApps = total > 0 || anyApps.data === true

  // While the fleet scans are pending the shell and tabs paint with section
  // skeletons; the first-run view only replaces them once no app is confirmed.
  const unknown = total === 0 && anyApps.isPending

  if (!unknown && (!hasApps || (deployStarted && !firstRunDone))) {
    const firstRun = (
      <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_20rem]">
        <div className="min-w-0 space-y-6">
          <FirstRunRecovery />
          <Suspense fallback={null}>
            <FirstRunStripLive
              onStarted={() => {
                setDeployStarted(true)
              }}
              onDone={() => {
                setFirstRunDone(true)
              }}
            />
            {deployStarted ? null : <FirstDeploy secondary />}
          </Suspense>
        </div>
        <div className="min-w-0 space-y-4 empty:hidden">
          {hasApps ? null : <RecommendationsLine showSetup={isRoot} />}
          <ModeCard />
          {isRoot ? (
            <Suspense fallback={null}>
              <BringExistingCard />
              <QuickstartCard />
            </Suspense>
          ) : null}
          <Suspense fallback={null}>
            <WhatsNewCard />
            <DashboardNotices />
          </Suspense>
        </div>
      </div>
    )
    // Keep the board tabs reachable before the first app so Metrics and saved boards are not hidden.
    return (
      <DashboardHero firstRun>
        {/* Keyed so the opening tab is picked again once it is known that no app exists. */}
        <DashboardViews
          key="first-run"
          start={firstRun}
          hasApps={hasApps}
          appCount={total}
          board={board}
          onTabChange={onTabChange}
        />
      </DashboardHero>
    )
  }

  return (
    <DashboardHero
      onCustomize={
        startShown
          ? () => {
              setEditing(true)
            }
          : undefined
      }
    >
      <DashboardViews
        key="fleet"
        start={
          <StartView
            sample={sample}
            editing={editing}
            onEditingDone={() => {
              setEditing(false)
            }}
            onShown={setStartShown}
          />
        }
        hasApps
        appCount={total}
        board={board}
        onTabChange={onTabChange}
      />
    </DashboardHero>
  )
}
