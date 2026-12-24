import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ClockGlassIcon,
  SquareGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatDateTime } from '@/lib/formatDate'
import {
  canStop,
  nextOldest,
  runPreviewBulk,
  type PreviewBulkAction,
  type PreviewBulkRun,
} from '../../lib/previewBulk'
import { previewEnvironmentKeys } from '../../queries/previewEnvironmentKeys'
import { previewsOverviewKey } from '../../queries/previewsOverview'
import type { PreviewEnvironment } from '../../types/previewEnvironment'

// Keeps the result list short enough to render without virtualizing.
const RESULTS_SHOWN = 50

interface Job {
  action: PreviewBulkAction
  items: PreviewEnvironment[]
}

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

export default function PreviewsBulkBar({
  previews,
  ticked,
  onTickedChange,
}: {
  previews: PreviewEnvironment[]
  ticked: ReadonlySet<string>
  onTickedChange: (ids: Set<string>) => void
}) {
  const { t } = useTranslation('previews')
  const [askRemove, setAskRemove] = useState(false)
  const [job, setJob] = useState<Job | null>(null)
  const selected = previews.filter((p) => ticked.has(p.preview_app_id))
  if (askRemove && selected.length === 0) setAskRemove(false)

  const stoppable = selected.filter(canStop)
  const oldest = nextOldest(previews, ticked)
  const name = (p: PreviewEnvironment) =>
    t('overview.row', { app: p.app_name, number: p.pr_number })
  const databases = selected.flatMap((p) =>
    (p.ephemeral_databases ?? []).map((d) => d.database_name),
  )
  const withDatabases = selected.filter(
    (p) => (p.ephemeral_databases ?? []).length > 0,
  ).length
  const databasesUnknown = selected.some((p) => p.databases_unknown)
  const isolated = selected.some(
    (p) => (p.database_isolations ?? []).length > 0,
  )

  return (
    <>
      {previews.length > 0 && (
        <div
          role="group"
          aria-label={t('overview.bulk.label')}
          className="flex flex-wrap items-center gap-2"
        >
          <Button
            variant="outline"
            size="sm"
            disabled={!oldest}
            onClick={() => {
              if (oldest) {
                onTickedChange(new Set(ticked).add(oldest.preview_app_id))
              }
            }}
          >
            {t('overview.bulk.selectOldest')}
          </Button>
          <p role="status" className="text-sm text-muted-foreground">
            {t('overview.bulk.selected', {
              selected: selected.length,
              total: previews.length,
            })}
          </p>
          {selected.length > 0 && (
            <>
              <Button
                variant="ghost"
                size="sm"
                onClick={() => onTickedChange(new Set())}
              >
                {t('overview.bulk.clear')}
              </Button>
              <div className="ml-auto flex flex-wrap items-center gap-2">
                {stoppable.length < selected.length && (
                  <span className="text-xs text-muted-foreground">
                    {t('overview.bulk.cannotStop', {
                      count: selected.length - stoppable.length,
                    })}
                  </span>
                )}
                <Button
                  writeAction
                  size="sm"
                  onClick={() => setJob({ action: 'extend', items: selected })}
                >
                  <ClockGlassIcon size="1.4em" />
                  {t('overview.bulk.extend')}
                </Button>
                <Button
                  writeAction
                  variant="outline"
                  size="sm"
                  disabled={stoppable.length === 0}
                  onClick={() => setJob({ action: 'stop', items: stoppable })}
                >
                  <SquareGlassIcon size="1.4em" />
                  {t('overview.bulk.stop')}
                </Button>
                <Button
                  writeAction
                  variant="destructive"
                  size="sm"
                  onClick={() => setAskRemove(true)}
                >
                  <TrashGlassIcon size="1.4em" />
                  {t('overview.bulk.remove')}
                </Button>
              </div>
            </>
          )}
        </div>
      )}
      <ConfirmDialog
        open={askRemove && selected.length > 0}
        onOpenChange={setAskRemove}
        tone="destructive"
        title={t('overview.bulk.removeTitle', { count: selected.length })}
        description={t('overview.bulk.removeBody')}
        confirmLabel={t('overview.bulk.removeConfirm', {
          count: selected.length,
        })}
        onConfirm={() => {
          setJob({ action: 'remove', items: selected })
          setAskRemove(false)
        }}
      >
        <ul className="grid max-h-40 gap-1 overflow-y-auto text-sm">
          {selected.map((p) => (
            <li key={p.preview_app_id} className="break-words">
              {name(p)}
            </li>
          ))}
        </ul>
        {(withDatabases > 0 || !databasesUnknown) && (
          <p className="text-sm font-medium break-words text-destructive">
            {withDatabases > 0
              ? t('overview.bulk.databases', {
                  count: withDatabases,
                  names: databases.join(', '),
                })
              : t('overview.bulk.noDatabases')}
          </p>
        )}
        {databasesUnknown && (
          <p className="text-sm font-medium text-destructive">
            {t('overview.bulk.databasesUnknown')}
          </p>
        )}
        {isolated && (
          <p className="text-sm text-muted-foreground">
            {t('overview.bulk.isolated')}
          </p>
        )}
      </ConfirmDialog>
      {job && (
        <RunDialog
          job={job}
          name={name}
          onSettled={(ids) =>
            onTickedChange(new Set([...ticked].filter((id) => !ids.has(id))))
          }
          onClose={() => setJob(null)}
        />
      )}
    </>
  )
}

function RunDialog({
  job,
  name,
  onSettled,
  onClose,
}: {
  job: Job
  name: (p: PreviewEnvironment) => string
  onSettled: (ids: Set<string>) => void
  onClose: () => void
}) {
  const { t } = useTranslation('previews')
  const queryClient = useQueryClient()
  const [sent, setSent] = useState(0)
  const [run, setRun] = useState<PreviewBulkRun | null>(null)
  const [confirmClose, setConfirmClose] = useState(false)
  const busy = run === null
  // Leaving or closing stops the requests that were not sent yet.
  const alive = useRef(true)
  const started = useRef(false)

  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !busy,
    enableBeforeUnload: () => busy,
    withResolver: true,
  })

  useEffect(() => {
    alive.current = true
    if (!started.current) {
      started.current = true
      void runPreviewBulk(
        job.action,
        job.items,
        () => alive.current,
        setSent,
      ).then((out) => {
        setRun(out)
        if (out.after) {
          queryClient.setQueryData(previewsOverviewKey, out.after)
        }
        void queryClient.invalidateQueries({
          queryKey: previewEnvironmentKeys.all,
        })
      })
    }
    return () => {
      alive.current = false
    }
  }, [job, queryClient])

  // Removed rows leave the selection once, when the run ends.
  const settled = useRef(false)
  useEffect(() => {
    if (!run || settled.current) return
    settled.current = true
    if (job.action !== 'remove') return
    onSettled(
      new Set(
        run.results
          .filter((r) => r.state === 'done' || r.state === 'gone')
          .map((r) => r.id),
      ),
    )
  }, [run, job, onSettled])

  const results = run?.results ?? []
  const done = results.filter((r) => r.state === 'done').length
  const gone = results.filter((r) => r.state === 'gone').length
  const left = results.length - done - gone
  // Problems first, so the cap never hides one behind a success.
  const ordered = [...results].sort(
    (a, b) => Number(a.state === 'done') - Number(b.state === 'done'),
  )
  const items = new Map(job.items.map((p) => [p.preview_app_id, p]))
  const limits = run?.after?.limits

  function close() {
    if (busy) setConfirmClose(true)
    else onClose()
  }

  return (
    <>
      <ModalShell
        open
        onOpenChange={(open) => {
          if (!open) close()
        }}
        keepOpenOnOutsidePress
        size="md"
        title={t(`overview.bulk.title.${job.action}`)}
        focusBody
      >
        <div className="grid gap-3 text-sm">
          <div role="status" className="grid gap-1">
            {busy ? (
              <>
                <p>
                  {t('overview.bulk.progress', {
                    sent,
                    total: job.items.length,
                  })}
                </p>
                <p className="text-muted-foreground">
                  {t('overview.bulk.keepOpen')}
                </p>
              </>
            ) : (
              <>
                <p className="font-medium">
                  {t(`overview.bulk.done.${job.action}`, { count: done })}
                </p>
                {gone > 0 && <p>{t('overview.bulk.gone', { count: gone })}</p>}
                {left > 0 && (
                  <p className="text-destructive">
                    {t('overview.bulk.left', { count: left })}
                  </p>
                )}
                {limits && (
                  <p className="text-muted-foreground">
                    {limits.max_total > 0
                      ? t('overview.liveOfLimit', {
                          live: limits.live_total,
                          max: limits.max_total,
                        })
                      : t('overview.liveNoLimit', { live: limits.live_total })}
                  </p>
                )}
                {job.action === 'stop' && done > 0 && (
                  <p className="text-muted-foreground">
                    {t('overview.bulk.stillCounts')}
                  </p>
                )}
              </>
            )}
          </div>
          {run?.stopped && (
            <p role="alert" className="text-destructive">
              {t(`overview.bulk.stopped.${run.stopped}`)}
            </p>
          )}
          {ordered.length > 0 && (
            <ul className="grid max-h-64 gap-1 overflow-y-auto">
              {ordered.slice(0, RESULTS_SHOWN).map((r) => {
                const item = items.get(r.id)
                return (
                  <li key={r.id} className="break-words">
                    <span className="font-medium">
                      {item ? name(item) : r.id}
                    </span>{' '}
                    <span className="text-muted-foreground">
                      {r.expiresAt
                        ? t('overview.bulk.expiresNow', {
                            when: formatDateTime(new Date(r.expiresAt)),
                          })
                        : t(`overview.bulk.state.${r.state}`)}
                      {r.message ? `: ${r.message}` : null}
                    </span>
                  </li>
                )
              })}
            </ul>
          )}
          {ordered.length > RESULTS_SHOWN && (
            <p className="text-muted-foreground">
              +{ordered.length - RESULTS_SHOWN}
            </p>
          )}
          <ModalFooter>
            <Button type="button" variant="outline" onClick={close}>
              {t('overview.bulk.close')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
      <ConfirmDialog
        open={blocker.status === 'blocked' || (confirmClose && busy)}
        onOpenChange={(open) => {
          if (open) return
          setConfirmClose(false)
          if (blocker.status === 'blocked') blocker.reset()
        }}
        title={t('overview.bulk.leaveTitle')}
        description={t('overview.bulk.leaveBody')}
        confirmLabel={t('overview.bulk.leave')}
        cancelLabel={t('overview.bulk.stay')}
        onConfirm={() => {
          alive.current = false
          onClose()
          if (blocker.status === 'blocked') blocker.proceed()
        }}
      />
    </>
  )
}

// ref: 488383ad2797
