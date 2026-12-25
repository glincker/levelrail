import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  errorBulkItems,
  errorUndoItems,
  runErrorBulk,
  type ErrorBulkItem,
  type ErrorBulkRun,
} from '../../lib/errorBulk'
import {
  errorKeys,
  fetchErrorIssue,
  setErrorStatus,
} from '../../queries/errorTracking'
import type { ErrorIssue, ErrorStatus } from '../../types/errorTracking'

// Keeps the result list short enough to render without virtualizing.
const PROBLEMS_SHOWN = 50

const ACTIONS = [
  { to: 'resolved', variant: 'default' },
  { to: 'ignored', variant: 'outline' },
  { to: 'open', variant: 'outline' },
] as const

const ACTION_KEY = {
  resolved: 'resolve',
  ignored: 'ignore',
  open: 'reopen',
} as const

interface Job {
  id: number
  kind: ErrorStatus | 'undo'
  items: ErrorBulkItem[]
}

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

export default function ErrorsBulkBar({
  app,
  shown,
  selected,
  canWrite,
  onSelectAll,
  onSettled,
}: {
  app: string
  shown: number
  selected: ErrorIssue[]
  canWrite: boolean
  onSelectAll: (on: boolean) => void
  /** Groups that changed or are gone, so they leave the selection. */
  onSettled: (fingerprints: string[]) => void
}) {
  const { t } = useTranslation('errors')
  const [ask, setAsk] = useState<ErrorStatus | null>(null)
  const [job, setJob] = useState<Job | null>(null)
  const asked = ask ? errorBulkItems(selected, ask) : []
  if (ask && asked.length === 0) setAsk(null)

  function start(kind: Job['kind'], items: ErrorBulkItem[]) {
    setJob((last) => ({ id: (last?.id ?? 0) + 1, kind, items }))
  }

  return (
    <>
      {shown > 0 && !canWrite && (
        <p className="text-sm text-muted-foreground">{t('bulk.noAccess')}</p>
      )}
      {shown > 0 && canWrite && (
        <div
          role="group"
          aria-label={t('bulk.label')}
          className="flex flex-wrap items-center gap-2 px-2"
        >
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              aria-label={t('bulk.selectShown')}
              checked={selected.length === shown}
              indeterminate={selected.length > 0 && selected.length < shown}
              onCheckedChange={(on) => onSelectAll(on)}
            />
            {t('bulk.selectShown')}
          </label>
          <p role="status" className="text-sm text-muted-foreground">
            {t('bulk.selected', { selected: selected.length, shown })}
          </p>
          {selected.length > 0 && (
            <div className="ml-auto flex flex-wrap gap-2">
              {ACTIONS.map((a) => (
                <Button
                  key={a.to}
                  type="button"
                  writeAction
                  size="sm"
                  variant={a.variant}
                  disabled={selected.every((s) => s.status === a.to)}
                  onClick={() => setAsk(a.to)}
                >
                  {t(`detail.${ACTION_KEY[a.to]}`)}
                </Button>
              ))}
            </div>
          )}
        </div>
      )}
      {ask && asked.length > 0 && (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) setAsk(null)
          }}
          title={t(`bulk.confirmTitle.${ask}`, { count: asked.length })}
          description={t(`bulk.confirmBody.${ask}`, { count: asked.length })}
          confirmLabel={t(`detail.${ACTION_KEY[ask]}`)}
          onConfirm={() => {
            start(ask, asked)
            setAsk(null)
          }}
        />
      )}
      {job && (
        <RunDialog
          key={job.id}
          app={app}
          job={job}
          onSettled={onSettled}
          onUndo={(items) => start('undo', items)}
          onClose={() => setJob(null)}
        />
      )}
    </>
  )
}

function RunDialog({
  app,
  job,
  onSettled,
  onUndo,
  onClose,
}: {
  app: string
  job: Job
  onSettled: (fingerprints: string[]) => void
  onUndo: (items: ErrorBulkItem[]) => void
  onClose: () => void
}) {
  const { t } = useTranslation('errors')
  const queryClient = useQueryClient()
  const [processed, setProcessed] = useState(0)
  const [run, setRun] = useState<ErrorBulkRun | null>(null)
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
      void runErrorBulk(
        job.items,
        {
          send: (fp, status) =>
            setErrorStatus(app, fp, status).then(() => undefined),
          read: (fp) => fetchErrorIssue(app, fp).then((d) => d.issue.status),
        },
        () => alive.current,
        setProcessed,
      ).then((out) => {
        setRun(out)
        onSettled(
          out.results
            .filter((r) => r.state === 'done' || r.state === 'gone')
            .map((r) => r.item.fingerprint),
        )
        void queryClient.invalidateQueries({ queryKey: errorKeys.all(app) })
      })
    }
    return () => {
      alive.current = false
    }
  }, [app, job, onSettled, queryClient])

  const results = run?.results ?? []
  const count = (state: string) =>
    results.filter((r) => r.state === state).length
  const done = count('done')
  const gone = count('gone')
  const changed = count('changed')
  const left = results.length - done - gone - changed
  const problems = results.filter((r) => r.state !== 'done')
  const undoable = job.kind === 'undo' ? [] : errorUndoItems(results)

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
        title={t(`bulk.title.${job.kind}`)}
        focusBody
      >
        <div className="grid gap-3 text-sm">
          <div role="status" className="grid gap-1">
            {busy ? (
              <>
                <p>
                  {t('bulk.progress', {
                    processed,
                    total: job.items.length,
                  })}
                </p>
                <p className="text-muted-foreground">{t('bulk.keepOpen')}</p>
              </>
            ) : (
              <>
                <p className="font-medium">
                  {t(`bulk.done.${job.kind}`, { count: done })}
                </p>
                {changed > 0 && <p>{t('bulk.changed', { count: changed })}</p>}
                {gone > 0 && <p>{t('bulk.gone', { count: gone })}</p>}
                {left > 0 && (
                  <p className="text-destructive">
                    {t('bulk.left', { count: left })}
                  </p>
                )}
              </>
            )}
          </div>
          {run?.stopped && (
            <p role="alert" className="text-destructive">
              {t(`bulk.stopped.${run.stopped}`)}
            </p>
          )}
          {problems.length > 0 && (
            <ul className="grid max-h-64 gap-1 overflow-y-auto">
              {problems.slice(0, PROBLEMS_SHOWN).map((r) => (
                <li key={r.item.fingerprint} className="break-words">
                  <span className="font-medium">{r.item.title}</span>{' '}
                  <span className="text-muted-foreground">
                    {t(`bulk.state.${r.state}`)}
                    {r.message ? `: ${r.message}` : null}
                  </span>
                </li>
              ))}
            </ul>
          )}
          {problems.length > PROBLEMS_SHOWN && (
            <p className="text-muted-foreground">
              +{problems.length - PROBLEMS_SHOWN}
            </p>
          )}
          <ModalFooter>
            {undoable.length > 0 && (
              <Button
                type="button"
                writeAction
                variant="outline"
                onClick={() => onUndo(undoable)}
              >
                {t('bulk.undo')}
              </Button>
            )}
            <Button type="button" variant="outline" onClick={close}>
              {t('bulk.close')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
      <ConfirmDialog
        open={busy && (blocker.status === 'blocked' || confirmClose)}
        onOpenChange={(open) => {
          if (open) return
          setConfirmClose(false)
          if (blocker.status === 'blocked') blocker.reset()
        }}
        title={t('bulk.leaveTitle')}
        description={t('bulk.leaveBody')}
        confirmLabel={t('bulk.leave')}
        cancelLabel={t('bulk.stay')}
        onConfirm={() => {
          alive.current = false
          onClose()
          if (blocker.status === 'blocked') blocker.proceed()
        }}
      />
    </>
  )
}

// ref: c5e019a04e00
