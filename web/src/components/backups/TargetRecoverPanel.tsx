import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { Progress } from '@/components/ui/progress'
import { LeaveRunDialog } from '../outageRecovery/LeaveRunDialog'
import {
  findFailedBackups,
  itemLabel,
  runRecover,
  TargetTestError,
  type RecoverItem,
  type RecoverResult,
  type RecoverState,
  type Unchecked,
} from '../../lib/targetRecover'
import type { BackupTarget } from '../../types/backupTarget'

const STATE_TONE: Record<RecoverState, string> = {
  waiting: 'text-muted-foreground',
  backingUp: 'text-foreground',
  succeeded: 'text-tone-success',
  failed: 'text-destructive',
  stillRunning: 'text-tone-warning',
  alreadyRunning: 'text-tone-warning',
  notNeeded: 'text-muted-foreground',
  notChecked: 'text-tone-warning',
}

const RETRY: RecoverState[] = ['waiting', 'failed', 'notChecked']

interface Problem {
  kind: 'test' | 'check'
  detail: string
}

const problemOf = (err: unknown): Problem => ({
  kind: err instanceof TargetTestError ? 'test' : 'check',
  detail: err instanceof Error ? err.message : '',
})

// After a new key or a passed test, offers to redo the backups that failed.
export function TargetRecoverPanel({
  target,
  token,
}: {
  target: BackupTarget
  /** Changes on every new save or passed test, to check again. */
  token: number
}) {
  const { t } = useTranslation('backupKeys')
  const [checked, setChecked] = useState(false)
  const [results, setResults] = useState<RecoverResult[]>([])
  const [unchecked, setUnchecked] = useState<Unchecked[]>([])
  const [problem, setProblem] = useState<Problem | null>(null)
  const [running, setRunning] = useState(false)
  const busy = useRef(false)

  // Leaving the page must not start more backups.
  const gone = useRef(false)
  useEffect(() => {
    gone.current = false
    return () => {
      gone.current = true
    }
  }, [])

  useEffect(() => {
    let stale = false
    // A run in progress keeps its own list; it re-reads each item itself.
    const skip = () => stale || busy.current
    findFailedBackups(target.id, skip).then(
      (found) => {
        if (skip()) return
        setProblem(null)
        setUnchecked(found.unchecked)
        setResults(found.items.map((i) => ({ ...i, state: 'waiting' })))
        setChecked(true)
      },
      (err: unknown) => {
        if (skip()) return
        setProblem(problemOf(err))
        setResults([])
        setUnchecked([])
        setChecked(true)
      },
    )
    return () => {
      stale = true
    }
  }, [target.id, token])

  const retry = results.filter((r) => RETRY.includes(r.state))

  async function run(items: RecoverItem[]) {
    busy.current = true
    setRunning(true)
    setProblem(null)
    const others = results.filter((r) => !items.some((i) => i.id === r.id))
    try {
      await runRecover(
        target.id,
        items.map(({ id, kind, app, name }) => ({ id, kind, app, name })),
        (next) => {
          setResults([...others, ...next])
        },
        () => gone.current,
      )
    } catch (err) {
      setProblem(problemOf(err))
    }
    busy.current = false
    setRunning(false)
  }

  const box = 'space-y-2 rounded-md border p-3 text-sm'
  if (!checked) {
    return (
      <p role="status" className="text-sm text-muted-foreground">
        {t('recover.checking', { name: target.name })}
      </p>
    )
  }
  if (!problem && results.length === 0 && unchecked.length === 0) return null

  const done = results.filter(
    (r) => r.state !== 'waiting' && r.state !== 'backingUp',
  ).length
  const started = results.some((r) => r.state !== 'waiting')

  return (
    <section
      className={box}
      aria-label={t('recover.label', { name: target.name })}
    >
      <h3 className="font-medium text-foreground">
        {t('recover.label', { name: target.name })}
      </h3>
      {problem ? (
        <p role="alert" className="text-destructive">
          {t(
            problem.kind === 'test'
              ? 'recover.testFailed'
              : 'recover.checkFailed',
            { detail: problem.detail },
          )}
        </p>
      ) : null}
      {results.length > 0 ? (
        <>
          {!started ? (
            <p>{t('recover.failed', { count: results.length })}</p>
          ) : null}
          <ul className="space-y-1" aria-live="polite">
            {results.map((r) => (
              <li key={r.id} className="flex flex-wrap items-baseline gap-2">
                <span className="font-mono break-all">{itemLabel(r)}</span>
                <span className="text-xs text-muted-foreground">
                  {t(`recover.kind.${r.kind}`)}
                </span>
                <span className={STATE_TONE[r.state]}>
                  {t(`recover.state.${r.state}`)}
                </span>
                {r.detail ? (
                  <span className="text-xs break-words text-muted-foreground">
                    {r.detail}
                  </span>
                ) : null}
              </li>
            ))}
          </ul>
        </>
      ) : null}
      {unchecked.length > 0 ? (
        <ul className="space-y-1 text-tone-warning">
          {unchecked.map((u) => (
            <li key={`${u.kind}:${u.label}`} className="break-words">
              {t(`recover.unchecked.${u.kind}`, {
                label: u.label,
                detail: u.detail,
              })}
            </li>
          ))}
        </ul>
      ) : null}
      {running ? (
        <>
          <Progress
            value={(done / Math.max(1, results.length)) * 100}
            aria-label={t('recover.progress', {
              done,
              total: results.length,
            })}
          />
          <p role="status" className="text-muted-foreground">
            {t('recover.progress', { done, total: results.length })}{' '}
            {t('recover.keepOpen')}
          </p>
        </>
      ) : null}
      {!running && retry.length > 0 ? (
        <Button size="sm" onClick={() => void run(retry)}>
          {t(started ? 'recover.retry' : 'recover.run')}
        </Button>
      ) : null}
      <p>
        <Link to="/recover" className="text-xs underline underline-offset-4">
          {t('recover.everything')}
        </Link>
      </p>
      <LeaveRunDialog
        running={running}
        title={t('recover.leaveTitle')}
        description={t('recover.leaveBody')}
        stay={t('recover.stay')}
        leave={t('recover.leave')}
      />
    </section>
  )
}

// ref: 29a851d75925
