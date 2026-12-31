import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  planRerun,
  readOutcomes,
  runRerun,
  RerunStopError,
  type RerunCandidate,
  type RerunOutcome,
  type RerunRequests,
  type RerunResult,
  type RerunStop,
} from '../../lib/rerunFailedRuns'
import { pipelineOverviewKeys } from '../../queries/pipelineOverview'
import {
  jsonInit,
  pipelineKeys,
  requestJson,
  keyedRequest,
} from '../../queries/pipelines'
import type { PipelineRunRowsPage } from '../../types/pipelineOverview'
import type { PipelineRun } from '../../types/pipelines'
import type { GlobalEnvironment } from '../../types/environment'

const PAGE_LIMIT = 200

function appUrl(app: string): string {
  return `/api/v1/apps/${encodeURIComponent(app)}`
}

function runUrl(app: string, id: string): string {
  return `${appUrl(app)}/pipeline-runs/${encodeURIComponent(id)}`
}

const requests: RerunRequests = {
  listRuns: (query) => {
    const q = new URLSearchParams({ limit: String(PAGE_LIMIT) })
    for (const [key, value] of Object.entries(query)) {
      if (value) q.set(key, value)
    }
    return requestJson<PipelineRunRowsPage>(
      `/api/v1/pipeline-runs?${q.toString()}`,
      'fetch pipeline runs',
    )
  },
  getRun: (app, id) =>
    requestJson<PipelineRun>(runUrl(app, id), 'fetch pipeline run'),
  getApp: (name) =>
    requestJson<{ environment_id?: string }>(appUrl(name), 'fetch app'),
  listEnvironments: () =>
    requestJson<GlobalEnvironment[]>(
      '/api/v1/environments',
      'list environments',
    ),
  rerun: (app, id) =>
    keyedRequest<unknown>(
      `${runUrl(app, id)}/rerun?failed=true`,
      'rerun failed jobs',
      jsonInit('POST'),
    ),
}

// An ended session must still reach sign in.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

export default function RerunFailedDialog({
  unclear,
  onClose,
}: {
  /** Runs whose rerun got no clear answer, never offered again. */
  unclear: Set<string>
  onClose: () => void
}) {
  const { t } = useTranslation('pipelines')
  const queryClient = useQueryClient()
  const alive = useRef(true)
  const started = useRef(false)
  const [picked, setPicked] = useState<Record<string, boolean>>({})
  // Fixed at the confirm click.
  const [job, setJob] = useState<RerunCandidate[] | null>(null)
  const [results, setResults] = useState<Record<string, RerunResult>>({})
  const [outcomes, setOutcomes] = useState<Record<string, RerunOutcome>>({})
  const [stopped, setStopped] = useState<RerunStop | null>(null)
  const [done, setDone] = useState(false)
  const [checking, setChecking] = useState(false)
  const [confirmClose, setConfirmClose] = useState(false)
  const busy = job !== null && !done

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  const plan = useQuery({
    queryKey: ['pipeline-rerun-plan'],
    queryFn: ({ signal }) =>
      planRerun(requests, unclear, Date.now(), () => !signal.aborted),
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
  })

  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !busy,
    enableBeforeUnload: () => busy,
    withResolver: true,
  })

  const candidates = plan.data?.candidates ?? []
  const isPicked = (c: RerunCandidate) =>
    !c.leftOut && (picked[c.row.id] ?? c.preselected)
  const selected = candidates.filter(isPicked)
  const shown = job ?? candidates
  const sent = Object.values(results)
  const startedItems = (job ?? []).filter(
    (c) => results[c.row.id]?.state === 'started',
  )
  const planStop =
    plan.error instanceof RerunStopError ? plan.error.stop : stopped

  function confirm() {
    if (started.current || selected.length === 0) return
    started.current = true
    const items = selected
    setJob(items)
    void runRerun(
      items,
      requests,
      unclear,
      () => alive.current,
      (r) => setResults((prev) => ({ ...prev, [r.id]: r })),
    ).then((stop) => {
      setStopped(stop)
      setDone(true)
      void queryClient.invalidateQueries({
        queryKey: pipelineOverviewKeys.all,
      })
      for (const app of new Set(items.map((c) => c.row.app))) {
        void queryClient.invalidateQueries({ queryKey: pipelineKeys.all(app) })
      }
    })
  }

  function check() {
    setChecking(true)
    void readOutcomes(startedItems, requests, () => alive.current).then(
      (out) => {
        setOutcomes(out.outcomes)
        setStopped((prev) => out.stopped ?? prev)
        setChecking(false)
      },
    )
  }

  function close() {
    if (busy) setConfirmClose(true)
    else onClose()
  }

  // What a rerun can change, which is also why the run is not ticked.
  function effects(c: RerunCandidate): string[] {
    if (c.preselected) return [t('attention.rerun.noDeploy')]
    const lines = [t('attention.rerun.notTicked')]
    const targets = c.targets.map((target) => {
      const name = target.environment
        ? `${target.name} (${target.environment})`
        : target.name
      if (target.protected === false) return name
      const note = target.protected
        ? t('attention.rerun.protected')
        : t('attention.rerun.protectionUnknown')
      return `${name}: ${note}`
    })
    if (c.hiddenTargets > 0) {
      targets.push(
        t('attention.rerun.hiddenTargets', { number: c.hiddenTargets }),
      )
    }
    if (targets.length > 0) {
      lines.push(
        t('attention.rerun.deploysTo', { targets: targets.join(', ') }),
      )
    }
    if (c.starts.length > 0) {
      lines.push(
        t('attention.rerun.starts', { pipelines: c.starts.join(', ') }),
      )
    }
    if (c.newerDeployment) lines.push(t('attention.rerun.newerDeployment'))
    if (!c.known) lines.push(t('attention.rerun.effectsUnknown'))
    if (c.otherEffects) lines.push(t('attention.rerun.otherEffects'))
    if (c.deploy !== 'no' || c.starts.length > 0) {
      lines.push(t('attention.rerun.oldCommit'))
    }
    return lines
  }

  function state(c: RerunCandidate): string | null {
    if (!job) {
      return c.leftOut ? t(`attention.rerun.leftOut.${c.leftOut}`) : null
    }
    const outcome = outcomes[c.row.id]
    if (outcome) return t(`attention.rerun.outcome.${outcome}`)
    const result = results[c.row.id]
    if (!result) return t('attention.rerun.waiting')
    const text = t(`attention.rerun.state.${result.state}`)
    return result.message ? `${text}: ${result.message}` : text
  }

  return (
    <>
      <ModalShell
        open
        onOpenChange={(open) => {
          if (!open) close()
        }}
        keepOpenOnOutsidePress
        size="lg"
        title={t('attention.rerun.title')}
        subtitle={t('attention.rerun.subtitle')}
        focusBody
      >
        <div className="grid gap-3 text-sm">
          <div role="status" className="grid gap-1">
            {plan.isPending && <p>{t('attention.rerun.checking')}</p>}
            {plan.data && candidates.length === 0 && (
              <p>{t('attention.rerun.none')}</p>
            )}
            {busy && (
              <p>
                {t('attention.rerun.progress', {
                  sent: sent.length,
                  total: job.length,
                })}{' '}
                {t('attention.rerun.keepOpen')}
              </p>
            )}
            {done && (
              <p className="font-medium">
                {t('attention.rerun.finished', {
                  count: startedItems.length,
                  total: job?.length ?? 0,
                })}
              </p>
            )}
          </div>
          {planStop && (
            <p role="alert" className="text-destructive">
              {t(`attention.rerun.stopped.${planStop}`)}
            </p>
          )}
          {plan.error && !planStop && (
            <p role="alert" className="text-destructive">
              {plan.error.message}
            </p>
          )}
          {plan.data?.more && <p>{t('attention.rerun.more')}</p>}
          <ul className="max-h-96 divide-y divide-border overflow-y-auto">
            {shown.map((c) => {
              const label = `${c.row.app} / ${c.row.pipeline} #${String(c.row.number)}`
              const status = state(c)
              return (
                <li key={c.row.id} className="flex items-start gap-2 py-2">
                  {!job && (
                    <Checkbox
                      aria-label={t('attention.rerun.pick', { run: label })}
                      checked={isPicked(c)}
                      disabled={Boolean(c.leftOut)}
                      onCheckedChange={(on) =>
                        setPicked((prev) => ({ ...prev, [c.row.id]: on }))
                      }
                    />
                  )}
                  <div className="grid min-w-0 flex-1 gap-0.5 break-words">
                    <p>
                      <span className="font-medium">{label}</span>
                      {c.row.ref ? (
                        <span className="ml-2 text-muted-foreground">
                          {c.row.ref}
                        </span>
                      ) : null}
                    </p>
                    <p className="text-muted-foreground">
                      {c.row.reason ?? t('attention.failed')}
                    </p>
                    {!c.leftOut &&
                      effects(c).map((line) => <p key={line}>{line}</p>)}
                    {status && <p className="font-medium">{status}</p>}
                  </div>
                </li>
              )
            })}
          </ul>
          <ModalFooter
            status={
              !job && selected.length > 0
                ? t('attention.rerun.canDeploy', {
                    count: selected.filter((c) => c.deploy !== 'no').length,
                  })
                : null
            }
          >
            <Button type="button" variant="outline" onClick={close}>
              {t('attention.rerun.close')}
            </Button>
            {done && startedItems.length > 0 && (
              <Button type="button" disabled={checking} onClick={check}>
                {t('attention.rerun.check')}
              </Button>
            )}
            {!job && (
              <Button
                writeAction
                type="button"
                disabled={selected.length === 0}
                onClick={confirm}
              >
                {t('attention.rerun.confirm', { count: selected.length })}
              </Button>
            )}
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
        title={t('attention.rerun.leaveTitle')}
        description={t('attention.rerun.leaveBody')}
        confirmLabel={t('attention.rerun.leave')}
        cancelLabel={t('attention.rerun.stay')}
        onConfirm={() => {
          alive.current = false
          onClose()
          if (blocker.status === 'blocked') blocker.proceed()
        }}
      />
    </>
  )
}

// ref: d5336c608dcb
