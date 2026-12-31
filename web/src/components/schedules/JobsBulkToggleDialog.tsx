import { LoadError } from '@/components/LoadError'
import { useEffect, useId, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useBlocker } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { formatDateTime } from '@/lib/formatDate'
import { ApiError } from '../../lib/apiError'
import { getStoredUsername } from '../../lib/authStore'
import { isValidTimeZone, nextRuns, parseCron } from '../../lib/cronNext'
import {
  fetchScheduledTasks,
  scheduledTaskKeys,
  setScheduledTaskEnabled,
} from '../../queries/scheduledTasks'
import type { ScheduledTask } from '../../types/scheduledTasks'

export type BulkJobsMode = 'pause' | 'enable'

// What this browser's pause stopped. updatedAt tells whether a job was touched since.
type Paused = Record<string, { at: string; updatedAt: string }>

type JobState =
  | 'waiting'
  | 'done'
  | 'already'
  | 'refused'
  | 'unclear'
  | 'changed'
  | 'unlisted'

const NOT_CONFIRMED: JobState[] = ['refused', 'unclear', 'changed', 'unlisted']

interface Outcome {
  state: JobState
  message?: string
  after?: ScheduledTask
}

interface JobResult {
  id: string
  name: string
  state: JobState
  message?: string
}

// Per user, so a shared browser never ticks someone else's pause. No name, no list.
function pausedKey(appName: string): string | null {
  const user = getStoredUsername()
  return user ? `jobs.paused.v1:${encodeURIComponent(user)}:${appName}` : null
}

function readPaused(appName: string): Paused {
  const key = pausedKey(appName)
  if (!key) return {}
  try {
    const raw: unknown = JSON.parse(window.localStorage.getItem(key) ?? '{}')
    if (!raw || typeof raw !== 'object') return {}
    const out: Paused = {}
    for (const [id, entry] of Object.entries(raw)) {
      const e = entry as Partial<Paused[string]> | null
      if (typeof e?.at === 'string' && typeof e.updatedAt === 'string') {
        out[id] = { at: e.at, updatedAt: e.updatedAt }
      }
    }
    return out
  } catch {
    return {}
  }
}

function writePaused(appName: string, paused: Paused): boolean {
  const key = pausedKey(appName)
  if (!key) return false
  try {
    if (Object.keys(paused).length === 0) {
      window.localStorage.removeItem(key)
    } else {
      window.localStorage.setItem(key, JSON.stringify(paused))
    }
    return true
  } catch {
    return false
  }
}

// A job seen on again, or deleted, no longer belongs to the pause list.
async function readJobs(appName: string): Promise<ScheduledTask[]> {
  const jobs = await fetchScheduledTasks(appName)
  const paused = readPaused(appName)
  const off = new Set(jobs.filter((j) => !j.enabled).map((j) => j.id))
  writePaused(
    appName,
    Object.fromEntries(Object.entries(paused).filter(([id]) => off.has(id))),
  )
  return jobs
}

function nextRunAfterEnable(job: ScheduledTask): number | null | undefined {
  const spec = parseCron(job.schedule)
  const zone = job.timezone || 'UTC'
  if (!spec || !isValidTimeZone(zone)) return undefined
  return nextRuns(spec, zone, Date.now(), 1)[0] ?? null
}

// An ended session must still reach sign in, or a signed out user keeps seeing cached data.
const leavingForAnotherPage = ({ next }: { next: { pathname: string } }) =>
  next.pathname !== '/login'

export function JobsBulkToggleDialog({
  appName,
  initialMode,
  jobLabel,
  onClose,
  onSeeRuns,
}: {
  appName: string
  initialMode: BulkJobsMode
  jobLabel: (job: ScheduledTask) => string
  onClose: () => void
  onSeeRuns: () => void
}) {
  const { t } = useTranslation('jobs')
  const id = useId()
  const queryClient = useQueryClient()
  const [mode, setMode] = useState(initialMode)
  // Each tick remembers the version it was made on; a changed job loses it.
  const [picked, setPicked] = useState<Record<string, string> | null>(null)
  const [busy, setBusy] = useState(false)
  const [results, setResults] = useState<JobResult[] | null>(null)
  const [problem, setProblem] = useState<string | null>(null)
  const [unsaved, setUnsaved] = useState(false)
  const [confirmClose, setConfirmClose] = useState(false)
  // Leaving or closing stops the requests that were not sent yet.
  const alive = useRef(true)
  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  const read = useQuery({
    queryKey: [...scheduledTaskKeys.all(appName), 'bulk'],
    queryFn: () => readJobs(appName),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  })
  const blocker = useBlocker({
    shouldBlockFn: leavingForAnotherPage,
    disabled: !busy,
    enableBeforeUnload: () => busy,
    withResolver: true,
  })

  const pausing = mode === 'pause'
  const jobs = read.data ?? []
  const listed = jobs.filter((j) => j.enabled === pausing)
  const paused = readPaused(appName)
  const unchanged = (j: ScheduledTask) =>
    paused[j.id]?.updatedAt === j.updated_at
  const chosen = listed.filter((j) =>
    picked ? picked[j.id] === j.updated_at : pausing || unchanged(j),
  )
  const selected = new Set(chosen.map((j) => j.id))
  const running = listed.filter((j) => j.running_since)
  const offCount = jobs.length - listed.length

  function toggle(jobId: string, on: boolean) {
    const next = listed.filter((j) =>
      j.id === jobId ? on : selected.has(j.id),
    )
    setPicked(Object.fromEntries(next.map((j) => [j.id, j.updated_at])))
  }

  // One request per job; an unclear answer is read again and never resent.
  async function change(job: ScheduledTask): Promise<Outcome> {
    const target = !pausing
    try {
      const after = await setScheduledTaskEnabled(appName, job.id, target)
      return after.enabled === target
        ? { state: 'done', after }
        : { state: 'unclear' }
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error)
      if (error instanceof ApiError && error.status < 500) {
        return { state: 'refused', message }
      }
      try {
        const after = (await fetchScheduledTasks(appName)).find(
          (j) => j.id === job.id,
        )
        if (after && after.enabled === target) {
          // Off after an unclear pause may be someone else's doing.
          return pausing ? { state: 'unlisted' } : { state: 'done', after }
        }
      } catch {
        // Stays unclear: the job could not be read either.
      }
      return { state: 'unclear', message }
    }
  }

  async function run() {
    const wanted = chosen.map((j) => ({
      id: j.id,
      name: jobLabel(j),
      shownAt: j.updated_at,
    }))
    setBusy(true)
    setProblem(null)
    setUnsaved(false)
    setConfirmClose(false)
    let rows: (JobResult & { shownAt: string })[] = wanted.map((w) => ({
      ...w,
      state: 'waiting',
    }))
    setResults(rows)
    let fresh: ScheduledTask[]
    try {
      fresh = await fetchScheduledTasks(appName)
    } catch (error) {
      setResults(null)
      setProblem(error instanceof Error ? error.message : String(error))
      setBusy(false)
      return
    }
    for (const [index, row] of rows.entries()) {
      if (!alive.current) break
      const job = fresh.find((j) => j.id === row.id)
      const outcome: Outcome = !job
        ? { state: 'refused', message: t('bulk.gone') }
        : job.enabled === !pausing
          ? { state: 'already' }
          : !pausing && job.updated_at !== row.shownAt
            ? { state: 'changed' }
            : await change(job)
      const list = readPaused(appName)
      if (pausing && outcome.after) {
        list[row.id] = {
          at: new Date().toISOString(),
          updatedAt: outcome.after.updated_at,
        }
        if (!writePaused(appName, list)) setUnsaved(true)
      } else if (
        !pausing &&
        (outcome.state === 'done' || outcome.state === 'already')
      ) {
        delete list[row.id]
        writePaused(appName, list)
      }
      rows = rows.map((r, i) =>
        i === index
          ? { ...row, state: outcome.state, message: outcome.message }
          : r,
      )
      setResults(rows)
    }
    setBusy(false)
    await queryClient.invalidateQueries({
      queryKey: scheduledTaskKeys.all(appName),
    })
  }

  function close() {
    if (busy) setConfirmClose(true)
    else onClose()
  }

  const done = (results ?? []).filter((r) => r.state === 'done')
  const failed = (results ?? []).filter((r) => NOT_CONFIRMED.includes(r.state))
  const names = (rows: { name: string }[]) => rows.map((r) => r.name).join(', ')

  function resumeThese() {
    const ids = new Set(done.map((r) => r.id))
    const list = readPaused(appName)
    const back = jobs.filter(
      (j) => ids.has(j.id) && list[j.id]?.updatedAt === j.updated_at,
    )
    setPicked(Object.fromEntries(back.map((j) => [j.id, j.updated_at])))
    setMode('enable')
    setResults(null)
  }

  function detail(job: ScheduledTask) {
    if (pausing) return null
    const entry = paused[job.id]
    const time = entry ? formatDateTime(new Date(entry.at)) : ''
    const next = job.after_job ? undefined : nextRunAfterEnable(job)
    const upstream = jobs.find((j) => j.id === job.after_job)
    const name = job.after_job_name || job.after_job
    return (
      <>
        {entry ? (
          <span className={unchanged(job) ? undefined : 'text-warning'}>
            {unchanged(job)
              ? t('bulk.pausedHere', { time })
              : t('bulk.changedSince', { time })}
          </span>
        ) : Object.keys(paused).length > 0 ? (
          <span>{t('bulk.notPausedHere')}</span>
        ) : null}
        {job.after_job ? (
          <span>
            {upstream && !upstream.enabled && !selected.has(upstream.id)
              ? t('bulk.afterOff', { name })
              : t('bulk.after', { name })}
          </span>
        ) : next !== undefined ? (
          <span>
            {next === null
              ? t('bulk.nextNever')
              : t('bulk.nextRun', { time: formatDateTime(new Date(next)) })}
          </span>
        ) : null}
      </>
    )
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
        title={t(pausing ? 'bulk.pauseTitle' : 'bulk.enableTitle', {
          app: appName,
        })}
        subtitle={t(pausing ? 'bulk.pauseSubtitle' : 'bulk.enableSubtitle')}
        focusBody
      >
        <div className="grid gap-3 text-sm">
          {read.isFetching && !results ? (
            <p role="status" className="text-muted-foreground">
              {t('bulk.reading')}
            </p>
          ) : null}
          {read.isError && !problem ? (
            <LoadError
              title={t('bulk.readFailed', { message: read.error.message })}
              error={read.error}
              onRetry={() => void read.refetch()}
            />
          ) : problem ? (
            <p role="alert" className="break-all text-destructive">
              {t('bulk.readFailed', {
                message: problem,
              })}
            </p>
          ) : null}
          {results ? (
            <>
              <ul className="grid max-h-64 gap-1 overflow-y-auto">
                {results.map((r) => (
                  <li key={r.id} className="break-all">
                    <span className="font-medium">{r.name}</span>{' '}
                    <span
                      className={
                        NOT_CONFIRMED.includes(r.state)
                          ? 'text-destructive'
                          : 'text-muted-foreground'
                      }
                    >
                      {t(`bulk.state.${mode}.${r.state}`)}
                      {r.message ? `: ${r.message}` : null}
                    </span>
                  </li>
                ))}
              </ul>
              <div role="status" className="grid gap-1">
                {busy ? (
                  <p className="text-muted-foreground">{t('bulk.keepOpen')}</p>
                ) : (
                  <p className="font-medium">
                    {t(pausing ? 'bulk.paused' : 'bulk.turnedOn', {
                      count: done.length,
                    })}
                  </p>
                )}
                {!busy && failed.length > 0 ? (
                  <p className="break-all text-destructive">
                    {t('bulk.notConfirmed', { names: names(failed) })}
                  </p>
                ) : null}
              </div>
              {unsaved ? (
                <p role="alert" className="break-all text-destructive">
                  {t('bulk.notSaved', { names: names(done) })}
                </p>
              ) : null}
            </>
          ) : read.data ? (
            <>
              {listed.length === 0 ? (
                <p>{t(pausing ? 'bulk.noneOn' : 'bulk.noneOff')}</p>
              ) : null}
              {!pausing &&
              listed.length > 0 &&
              Object.keys(paused).length === 0 ? (
                <p>{t('bulk.noList')}</p>
              ) : null}
              <ul className="grid max-h-64 gap-2 overflow-y-auto">
                {listed.map((job) => (
                  <li key={job.id} className="flex items-start gap-2">
                    <Checkbox
                      className="mt-0.5"
                      aria-label={jobLabel(job)}
                      aria-describedby={`${id}-${job.id}`}
                      checked={selected.has(job.id)}
                      onCheckedChange={(on) => toggle(job.id, on)}
                    />
                    <span className="grid min-w-0 gap-0.5">
                      <span className="break-all">
                        {jobLabel(job)}
                        {job.source === 'spec' ? (
                          <span className="text-muted-foreground">
                            {' '}
                            ({t('specManaged')})
                          </span>
                        ) : null}
                      </span>
                      <span
                        id={`${id}-${job.id}`}
                        className="grid text-xs text-muted-foreground"
                      >
                        {detail(job)}
                      </span>
                    </span>
                  </li>
                ))}
              </ul>
              {pausing && offCount > 0 ? (
                <p className="text-muted-foreground">
                  {t('bulk.alreadyOff', { count: offCount })}
                </p>
              ) : null}
              {pausing && running.length > 0 ? (
                <div className="flex flex-wrap items-center gap-2">
                  <p className="break-all text-warning">
                    {t('bulk.running', {
                      names: running.map(jobLabel).join(', '),
                    })}
                  </p>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={onSeeRuns}
                  >
                    {t('bulk.seeRuns')}
                  </Button>
                </div>
              ) : null}
              {pausing && jobs.some((j) => j.after_job) ? (
                <p className="text-muted-foreground">{t('bulk.chainNote')}</p>
              ) : null}
              {listed.some((j) => j.source === 'spec') ? (
                <p className="text-warning">{t('bulk.specNote')}</p>
              ) : null}
              {!pausing && listed.length > 0 ? (
                <p className="text-muted-foreground">{t('bulk.accessNote')}</p>
              ) : null}
            </>
          ) : null}
          <ModalFooter>
            <Button type="button" variant="outline" onClick={close}>
              {t(results ? 'bulk.close' : 'bulk.cancel')}
            </Button>
            {results ? (
              pausing && !busy && done.length > 0 ? (
                <Button
                  type="button"
                  disabled={read.isFetching}
                  onClick={resumeThese}
                >
                  {t('bulk.resumeThese', { count: done.length })}
                </Button>
              ) : null
            ) : (
              <Button
                type="button"
                disabled={busy || read.isFetching || chosen.length === 0}
                onClick={() => {
                  void run()
                }}
              >
                {t(pausing ? 'bulk.pauseAction' : 'bulk.enableAction', {
                  count: chosen.length,
                })}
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

// ref: 2dbdb436849f
