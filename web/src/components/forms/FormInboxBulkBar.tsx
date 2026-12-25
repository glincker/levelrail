import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  BanGlassIcon,
  DownloadGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatDateTime } from '@/lib/formatDate'
import {
  runFormBulk,
  type FormBulkAction,
  type FormBulkRun,
} from '../../lib/formBulk'
import {
  deleteSubmission,
  formKeys,
  readSubmission,
  setSubmissionSpam,
  type FormSubmission,
} from '../../queries/forms'

// Keeps the result list short enough to render without virtualizing.
const PROBLEMS_SHOWN = 50

interface Job {
  action: FormBulkAction
  items: FormSubmission[]
}

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

export default function FormInboxBulkBar({
  app,
  form,
  shown,
  selected,
  more,
  exportHref,
  rowDelete,
  onRowDeleteClose,
  onSelectAll,
  onSettled,
}: {
  app: string
  form: string
  shown: number
  selected: FormSubmission[]
  more: boolean
  exportHref: string
  rowDelete: FormSubmission | null
  onRowDeleteClose: () => void
  onSelectAll: (on: boolean) => void
  /** Ids that are deleted or gone, so they leave the selection. */
  onSettled: (ids: number[]) => void
}) {
  const { t } = useTranslation('forms')
  const [askSelected, setAskSelected] = useState(false)
  const [job, setJob] = useState<Job | null>(null)
  if (askSelected && selected.length === 0) setAskSelected(false)

  const doomed = rowDelete ? [rowDelete] : askSelected ? selected : []
  const toSpam = selected.filter((s) => !s.spam)
  const toInbox = selected.filter((s) => s.spam)

  function closeConfirm() {
    setAskSelected(false)
    onRowDeleteClose()
  }

  return (
    <>
      {shown > 0 && (
        <div
          role="group"
          aria-label={t('inbox.bulk.label')}
          className="flex flex-wrap items-center gap-2"
        >
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              aria-label={t('inbox.bulk.selectShown')}
              checked={selected.length === shown}
              indeterminate={selected.length > 0 && selected.length < shown}
              onCheckedChange={(on) => onSelectAll(on)}
            />
            {t('inbox.bulk.selectShown')}
          </label>
          <p role="status" className="text-sm text-muted-foreground">
            {t('inbox.bulk.selected', { selected: selected.length, shown })}
            {more ? ` ${t('inbox.bulk.moreNotLoaded')}` : null}
          </p>
          {selected.length > 0 && (
            <div className="ml-auto flex flex-wrap gap-2">
              <Button
                writeAction
                size="sm"
                disabled={toSpam.length === 0}
                onClick={() => setJob({ action: 'spam', items: toSpam })}
              >
                <BanGlassIcon size="1.4em" />
                {t('inbox.markSpam')}
              </Button>
              <Button
                writeAction
                variant="outline"
                size="sm"
                disabled={toInbox.length === 0}
                onClick={() => setJob({ action: 'unspam', items: toInbox })}
              >
                {t('inbox.markNotSpam')}
              </Button>
              <Button
                writeAction
                variant="destructive"
                size="sm"
                onClick={() => setAskSelected(true)}
              >
                <TrashGlassIcon size="1.4em" />
                {t('inbox.remove')}
              </Button>
            </div>
          )}
        </div>
      )}
      <ConfirmDialog
        open={doomed.length > 0}
        onOpenChange={(open) => {
          if (!open) closeConfirm()
        }}
        tone="destructive"
        title={t('inbox.bulk.deleteTitle', { count: doomed.length, form })}
        description={t('inbox.bulk.deleteBody')}
        confirmLabel={t('inbox.bulk.deleteConfirm', { count: doomed.length })}
        onConfirm={() => {
          setJob({ action: 'delete', items: doomed })
          closeConfirm()
        }}
      >
        <a
          href={exportHref}
          download
          className={buttonVariants({ variant: 'outline', size: 'sm' })}
        >
          <DownloadGlassIcon size="1.4em" />
          {t('inbox.bulk.exportFirst')}
        </a>
      </ConfirmDialog>
      {job && (
        <RunDialog
          app={app}
          form={form}
          job={job}
          onSettled={onSettled}
          onClose={() => setJob(null)}
        />
      )}
    </>
  )
}

function RunDialog({
  app,
  form,
  job,
  onSettled,
  onClose,
}: {
  app: string
  form: string
  job: Job
  onSettled: (ids: number[]) => void
  onClose: () => void
}) {
  const { t } = useTranslation('forms')
  const queryClient = useQueryClient()
  const [sent, setSent] = useState(0)
  const [run, setRun] = useState<FormBulkRun | null>(null)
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
      const { action, items } = job
      void runFormBulk(
        action,
        items.map((s) => s.id),
        {
          send: (id) =>
            action === 'delete'
              ? deleteSubmission(app, form, id)
              : setSubmissionSpam(app, form, id, action === 'spam'),
          read: (id) => readSubmission(app, form, id),
        },
        () => alive.current,
        setSent,
      ).then((out) => {
        setRun(out)
        if (action === 'delete') {
          onSettled(
            out.results
              .filter((r) => r.state === 'done' || r.state === 'gone')
              .map((r) => r.id),
          )
        }
        void queryClient.invalidateQueries({ queryKey: formKeys.all(app) })
      })
    }
    return () => {
      alive.current = false
    }
  }, [app, form, job, onSettled, queryClient])

  const results = run?.results ?? []
  const done = results.filter((r) => r.state === 'done').length
  const gone = results.filter((r) => r.state === 'gone').length
  const problems = results.filter((r) => r.state !== 'done')
  const left = problems.length - gone
  const at = new Map(job.items.map((s) => [s.id, s.created_at]))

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
        title={t(`inbox.bulk.title.${job.action}`, { form })}
        focusBody
      >
        <div className="grid gap-3 text-sm">
          <div role="status" className="grid gap-1">
            {busy ? (
              <>
                <p>
                  {t('inbox.bulk.progress', { sent, total: job.items.length })}
                </p>
                <p className="text-muted-foreground">
                  {t('inbox.bulk.keepOpen')}
                </p>
              </>
            ) : (
              <>
                <p className="font-medium">
                  {t(`inbox.bulk.done.${job.action}`, { count: done })}
                </p>
                {gone > 0 && <p>{t('inbox.bulk.gone', { count: gone })}</p>}
                {left > 0 && (
                  <p className="text-destructive">
                    {t('inbox.bulk.left', { count: left })}
                  </p>
                )}
              </>
            )}
          </div>
          {run?.stopped && (
            <p role="alert" className="text-destructive">
              {t(`inbox.bulk.stopped.${run.stopped}`)}
            </p>
          )}
          {problems.length > 0 && (
            <ul className="grid max-h-64 gap-1 overflow-y-auto">
              {problems.slice(0, PROBLEMS_SHOWN).map((r) => (
                <li key={r.id} className="break-words">
                  <span className="font-medium">
                    {t('inbox.bulk.item', {
                      id: r.id,
                      time: formatDateTime(new Date(at.get(r.id) ?? 0)),
                    })}
                  </span>{' '}
                  <span className="text-muted-foreground">
                    {t(`inbox.bulk.state.${r.state}`)}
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
            <Button type="button" variant="outline" onClick={close}>
              {t('inbox.bulk.close')}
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
        title={t('inbox.bulk.leaveTitle')}
        description={t('inbox.bulk.leaveBody')}
        confirmLabel={t('inbox.bulk.leave')}
        cancelLabel={t('inbox.bulk.stay')}
        onConfirm={() => {
          alive.current = false
          onClose()
          if (blocker.status === 'blocked') blocker.proceed()
        }}
      />
    </>
  )
}

// ref: fad9faf57cd2
