import { lazy, Suspense, useEffect, useReducer, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { PageHeader } from '@/components/shell/PageHeader'
import { SkeletonTile } from '@/components/kit/Skeleton'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Progress } from '@/components/ui/progress'
import { ApiError } from '../../lib/apiError'
import {
  queryOf,
  rowKey,
  type Recovery,
  type RecoveryItem,
  type RecoverySearch,
} from '../../lib/outageRecovery'
import {
  useCheckRecovery,
  useRecovery,
  useRecoveryRun,
} from '../../queries/outageRecovery'
import { ConfirmRunDialog } from './ConfirmRunDialog'
import { LeaveRunDialog } from './LeaveRunDialog'
import { RecoveryKindSection } from './RecoveryKindSection'
import { RecoveryOverview } from './RecoveryOverview'
import { initialRun, runReducer, selectedItems } from './runState'
import { WindowControls } from './WindowControls'

const InterruptedWorkPanel = lazy(
  () => import('../interruptedWork/InterruptedWorkPanel'),
)

export function RecoveryPage({
  search,
  onSearch,
}: {
  search: RecoverySearch
  onSearch: (next: RecoverySearch) => void
}) {
  const { t } = useTranslation('outageRecovery')
  const query = queryOf(search)
  const read = useRecovery(query)
  const again = useCheckRecovery(query)
  const [run, dispatch] = useReducer(runReducer, initialRun)
  const [confirming, setConfirming] = useState<RecoveryItem[] | null>(null)
  const alive = useRef(true)
  const stop = useRef(false)
  const busy = run.phase === 'running'
  const send = useRecoveryRun((stopped) => {
    dispatch({ type: 'end', stopped })
  })

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  const windowKey = JSON.stringify(query)
  const [shownKey, setShownKey] = useState(windowKey)
  if (shownKey !== windowKey && !busy) {
    setShownKey(windowKey)
    setConfirming(null)
    dispatch({ type: 'reset' })
  }

  const data = read.data
  const selected = data ? selectedItems(run, data) : []
  const done = run.queue.filter((i) => {
    const state = run.results[rowKey(i)]?.state
    return state !== undefined && state !== 'sending'
  }).length
  const count = (state: string) =>
    Object.values(run.results).filter((r) => r.state === state).length

  function start(items: RecoveryItem[], shown: Recovery) {
    if (busy || items.length === 0) return
    setConfirming(null)
    stop.current = false
    again.reset()
    dispatch({ type: 'start', items })
    send.mutate({
      items,
      window: { since: shown.since, until: shown.until, app: query?.app },
      shouldStop: () => stop.current || !alive.current,
      onResult: (key, result) => {
        dispatch({ type: 'result', key, result })
      },
    })
  }

  const denied = read.error instanceof ApiError && read.error.status === 403

  return (
    <div className="space-y-4">
      <PageHeader title={t('page.title')} description={t('page.description')} />
      <Suspense fallback={null}>
        <InterruptedWorkPanel />
      </Suspense>
      <WindowControls
        search={search}
        disabled={busy}
        onChange={(next) => {
          again.reset()
          onSearch(next)
        }}
      />
      {query === null ? (
        <p className="text-sm text-muted-foreground">{t('window.pick')}</p>
      ) : null}
      {read.isLoading ? (
        <div role="status" aria-busy="true" aria-label={t('page.loading')}>
          <SkeletonTile className="h-40" />
        </div>
      ) : null}
      {denied ? (
        <EmptyState
          icon={<TriangleAlertGlassIcon size="1.4em" />}
          title={t('page.deniedTitle')}
          description={t('page.deniedBody')}
        />
      ) : null}
      {read.error && !denied ? (
        <div className="space-y-2">
          <ApiErrorAlert error={read.error} />
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void read.refetch()}
          >
            {t('page.retry')}
          </Button>
        </div>
      ) : null}
      {data && !denied ? (
        <>
          <RecoveryOverview data={data} app={search.app} />
          {data.kinds.map((section) => (
            <RecoveryKindSection
              key={section.kind}
              section={section}
              run={run}
              onPick={(keys, value) => {
                dispatch({ type: 'pick', keys, value })
              }}
            />
          ))}
          <div className="sticky bottom-0 space-y-2 rounded-md border bg-card p-3 text-card-foreground max-sm:bottom-16">
            <div aria-live="polite" className="space-y-1 text-sm">
              {busy ? (
                <p>
                  {t('run.progress', { done, total: run.queue.length })}{' '}
                  {t('run.keepOpen')}
                </p>
              ) : null}
              {run.phase === 'done' ? (
                <p>
                  {t('run.ended', {
                    started: count('started'),
                    refused: count('refused'),
                    unclear: count('unclear'),
                    skipped: count('skipped'),
                  })}
                </p>
              ) : null}
              {run.stopped ? (
                <p className="text-destructive">
                  {t(`run.stopped.${run.stopped}`)}
                </p>
              ) : null}
              {again.data && again.data.since === data.since ? (
                <p>
                  {again.data.failed === 0
                    ? t('run.checkedNone')
                    : t('run.checked', { count: again.data.failed })}
                </p>
              ) : null}
            </div>
            {busy ? (
              <Progress
                value={(done / Math.max(1, run.queue.length)) * 100}
                aria-label={t('run.progress', {
                  done,
                  total: run.queue.length,
                })}
              />
            ) : null}
            {again.error ? <ApiErrorAlert error={again.error} /> : null}
            <div className="flex flex-wrap items-center gap-2">
              {busy ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    stop.current = true
                  }}
                >
                  {t('run.stop')}
                </Button>
              ) : (
                <>
                  <Button
                    type="button"
                    size="sm"
                    disabled={selected.length === 0}
                    onClick={() => {
                      setConfirming(selected)
                    }}
                  >
                    {t('run.start', { count: selected.length })}
                  </Button>
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={again.isPending}
                    onClick={() => {
                      again.mutate(data)
                    }}
                  >
                    {t('run.check')}
                  </Button>
                </>
              )}
            </div>
          </div>
        </>
      ) : null}
      {confirming && data ? (
        <ConfirmRunDialog
          items={confirming}
          onClose={() => {
            setConfirming(null)
          }}
          onConfirm={() => {
            start(confirming, data)
          }}
        />
      ) : null}
      <LeaveRunDialog
        running={busy}
        title={t('leave.title')}
        description={t('leave.body')}
        stay={t('leave.stay')}
        leave={t('leave.leave')}
      />
    </div>
  )
}

// ref: c10d301e8165
