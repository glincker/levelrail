import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { RocketGlassIcon, SearchGlassIcon } from '@thesvg/ui-react'
import type { DeployAttempt } from '../types/deployAttempt'
import type { ReconcileCondition } from '../types/deploy'
import { useApp } from '../queries/apps'
import {
  fetchDeployAttemptsPage,
  olderDeployAttemptsCursor,
} from '../queries/deployAttempts'
import { useProtectedEnvironment } from '../queries/environments'
import {
  EMPTY_DEPLOY_FILTERS,
  filterDeployAttempts,
  hasActiveDeployFilters,
} from '../lib/deployAttemptFilter'
import { readHistoryView, writeHistoryView } from '../lib/deployViewUrl'
import { DeployAttemptFilterBar } from './DeployAttemptFilters'
import { DeployAttemptRow } from './DeployAttemptRow'
import { DeployBisectPanel } from './DeployBisectPanel'
import { DeployHistoryStrip } from './deployHistory/DeployHistoryStrip'
import { useRollbackAttempt } from '../hooks/useRollbackAttempt'
import {
  matchesDeployKind,
  summarizeDeploys,
  type DeployKindFilter,
} from '../lib/deployHistorySummary'
import { useRollbackTargets } from '../queries/deployGate'
import { RollbackUnavailable } from './RollbackUnavailable'
import { ProtectedEnvironmentNotice } from './ProtectedEnvironmentNotice'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { useDomainUrl } from './overview/useAppUrl'

// DeployAttemptsList renders GET /api/v1/apps/{name}/deploy-attempts'
// real, row-per-attempt history (internal/api/deploy_attempts.go), the
// list this task's own design note exists to unblock: a status, an
// image tag, a timestamp, a link into the already-existing (previously
// orphaned) SSE log viewer route, and, for a past successful attempt, a
// "Rollback to this build" action. Rollback needs no dedicated backend
// endpoint: it is exactly POST /api/v1/apps/{name}/deploys
// (useTriggerDeploy, the same mutation DeployTriggerForm's "existing
// image" tab already calls) given that attempt's own Image, per
// handleTriggerDeploy's own doc comment framing a redeploy to an older
// tag as identical to one to a newer tag.
//
// Newest-first. The server sends one page; "Load older" follows its cursor,
// and a newer deploy landing restarts from the fresh first page so no row is skipped.
//
// conditions is optional and only used for the latest attempt's badge
// (which stage is running or failed, see lib/deployStages.ts): older
// attempts have no reconcile-status signal to draw on.
export function DeployAttemptsList({
  appName,
  attempts: firstPage,
  conditions = [],
  onDeploy,
}: {
  appName: string
  attempts: DeployAttempt[]
  conditions?: ReconcileCondition[]
  onDeploy?: () => void
}) {
  // Capped at 2: a comparison is always between exactly two points (or
  // one point and "current", the per-row Compare-to-current button
  // below), so a third pick replaces the oldest selection rather than
  // growing an N-way comparison this feature doesn't support. Declared
  // before the empty-state early return below so hook order stays fixed
  // regardless of attempts.length.
  const [selected, setSelected] = useState<string[]>([])
  const baseId = firstPage[0]?.id
  const [olderState, setOlderState] = useState<{
    base: string | undefined
    rows: DeployAttempt[]
    cursor: string | null
  } | null>(null)
  const [loadingOlder, setLoadingOlder] = useState(false)
  const [olderError, setOlderError] = useState<{
    base: string | undefined
    error: unknown
  } | null>(null)
  const older =
    olderState !== null && olderState.base === baseId
      ? olderState
      : { base: baseId, rows: [], cursor: olderDeployAttemptsCursor(appName) }
  const attempts = [
    ...firstPage,
    ...older.rows.filter((r) => !firstPage.some((a) => a.id === r.id)),
  ]
  const loadOlder = () => {
    if (!older.cursor || loadingOlder) return
    setLoadingOlder(true)
    setOlderError(null)
    fetchDeployAttemptsPage(appName, older.cursor)
      .then((page) => {
        setOlderState({
          base: baseId,
          rows: [...older.rows, ...page.attempts],
          cursor: page.next,
        })
      })
      .catch((error: unknown) => {
        setOlderError({ base: baseId, error })
      })
      .finally(() => {
        setLoadingOlder(false)
      })
  }
  const [ackProtected, setAckProtected] = useState(false)
  const [view, setView] = useState(readHistoryView)
  const { filters, kind } = view
  const changeView = (next: typeof view) => {
    setView(next)
    writeHistoryView(next.filters, next.kind)
  }
  const setFilters = (next: typeof filters) =>
    changeView({ filters: next, kind })
  const setKind = (next: DeployKindFilter) =>
    changeView({ filters, kind: next })
  // A restored filter opens the bar, or the list would look short for no reason.
  const [filtersOpen, setFiltersOpen] = useState(() =>
    hasActiveDeployFilters(view.filters),
  )
  const { t } = useTranslation('common')
  const { data: app } = useApp(appName)
  const toUrl = useDomainUrl()
  const targetsQuery = useRollbackTargets(appName)
  const rollbackTargets = targetsQuery.data
  const primaryDomain = app?.domains?.[0]
  const visitUrl = primaryDomain ? toUrl(primaryDomain) : undefined
  const protectedEnv = useProtectedEnvironment(app)
  const { rollback, blocked: rollbackBlocked } = useRollbackAttempt(
    appName,
    protectedEnv,
    ackProtected,
  )

  if (attempts.length === 0) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>{t('deployHistory.title')}</CardTitle>
        </CardHeader>
        <CardContent>
          <EmptyState
            compact
            icon={<RocketGlassIcon className="size-6" />}
            title={t('deployHistory.emptyTitle')}
            description={t('deployHistory.emptyHint')}
            action={
              onDeploy ? (
                <Button size="sm" onClick={onDeploy}>
                  <RocketGlassIcon
                    className="size-5"
                    data-icon="inline-start"
                  />
                  {t('deployHistory.deployNow')}
                </Button>
              ) : undefined
            }
          />
        </CardContent>
      </Card>
    )
  }

  const latestAttemptId = attempts[0]?.id
  const summary = summarizeDeploys(attempts)
  const matching = filterDeployAttempts(attempts, filters).filter((a) =>
    matchesDeployKind(a, kind),
  )

  const toggleSelected = (id: string) => {
    setSelected((prev) => {
      if (prev.includes(id)) return prev.filter((x) => x !== id)
      if (prev.length < 2) return [...prev, id]
      return [...prev.slice(1), id]
    })
  }

  // Ordered oldest-first so "from" always reads as the earlier deploy
  // regardless of the order the two rows were clicked in.
  const compareSelectedSearch = (() => {
    if (selected.length !== 2) return null
    const [a, b] = selected
      .map((id) => attempts.find((x) => x.id === id))
      .filter((x): x is DeployAttempt => x !== undefined)
      .sort(
        (x, y) =>
          new Date(x.started_at).getTime() - new Date(y.started_at).getTime(),
      )
    if (!a || !b) return null
    return { from: a.id, to: b.id }
  })()

  const rowFor = (a: DeployAttempt) => (
    <DeployAttemptRow
      key={a.id}
      appName={appName}
      visitUrl={visitUrl}
      attempt={a}
      lastGood={summary.lastGood}
      comparing={selected.length > 0}
      rollbackTarget={rollbackTargets?.find((r) => r.deploy_id === a.id)}
      isLatestAttempt={a.id === latestAttemptId}
      conditions={conditions}
      isSelected={selected.includes(a.id)}
      onToggleSelected={() => toggleSelected(a.id)}
      protectedEnv={protectedEnv}
      ackProtected={ackProtected}
    />
  )

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 space-y-0">
        <CardTitle>{t('deployHistory.title')}</CardTitle>
        {onDeploy ? (
          <Button size="sm" onClick={onDeploy} className="ml-auto">
            <RocketGlassIcon className="size-5" data-icon="inline-start" />
            {t('deployHistory.deployNow')}
          </Button>
        ) : null}
      </CardHeader>
      <CardContent className="space-y-3">
        <DeployHistoryStrip
          appName={appName}
          summary={summary}
          kind={kind}
          onKind={setKind}
          filtersOpen={filtersOpen}
          onToggleFilters={() => setFiltersOpen((v) => !v)}
          compareSearch={compareSelectedSearch}
          selectedCount={selected.length}
          onPreselect={(ids) => setSelected(ids)}
          onRollbackLastGood={rollback}
          rollbackBlocked={rollbackBlocked}
        />
        {targetsQuery.isError && !rollbackTargets ? (
          <RollbackUnavailable onRetry={() => void targetsQuery.refetch()} />
        ) : null}
        <DeployBisectPanel
          appName={appName}
          attempts={attempts}
          renderRelease={(a) => rowFor(a)}
        />
        {protectedEnv?.protected ? (
          <ProtectedEnvironmentNotice
            id="deploy-attempts-ack-protected"
            environmentName={protectedEnv.name}
            acknowledged={ackProtected}
            onAcknowledgedChange={setAckProtected}
          />
        ) : null}
        {filtersOpen ? (
          <DeployAttemptFilterBar
            attempts={attempts}
            filters={filters}
            onChange={setFilters}
          />
        ) : null}
        {matching.length === 0 ? (
          <EmptyState
            compact
            icon={<SearchGlassIcon className="size-6" />}
            title={t('deployHistory.filters.noMatch')}
            description={t('deployHistory.filters.noMatchHint')}
            action={
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  changeView({ filters: EMPTY_DEPLOY_FILTERS, kind: 'all' })
                }}
              >
                {t('deployHistory.filters.clear')}
              </Button>
            }
          />
        ) : (
          <ul className="-mx-4 -mb-4 border-t border-border">
            {matching.map((a) => rowFor(a))}
          </ul>
        )}
        {older.cursor && olderError && olderError.base === baseId ? (
          <div className="pt-4">
            <LoadError
              title={t('deployHistory.loadOlderFailed')}
              error={olderError.error}
              onRetry={loadOlder}
            />
          </div>
        ) : older.cursor ? (
          <div className="flex justify-center pt-4">
            <Button
              size="sm"
              variant="outline"
              disabled={loadingOlder}
              onClick={loadOlder}
            >
              {t('deployHistory.loadOlder')}
            </Button>
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}
