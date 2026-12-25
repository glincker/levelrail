import { useEffect, useId, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { NativeSelect } from '@/components/ui/native-select'
import { useBackupTargetsOptional } from '../../queries/backupTargets'
import { databaseKeys, useStartDatabase } from '../../queries/databases'
import {
  isRefusal,
  readDatabaseState,
  retireDatabase,
  unusedReportQueryOptions,
  type DatabaseState,
  type RetireOutcome,
  type RetireStep,
  type UnusedDatabase,
} from '../../queries/unusedReport'

const STEPS: RetireStep[] = ['check', 'backup', 'pin', 'stop']

type StartResult =
  | { kind: 'started' }
  | { kind: 'failed'; detail: string }
  | { kind: 'unclear'; state: DatabaseState }

export function RetireDatabaseDialog({
  database,
  onClose,
}: {
  database: UnusedDatabase
  onClose: () => void
}) {
  const { t } = useTranslation('cleanup')
  const id = useId()
  const queryClient = useQueryClient()
  const targets = useBackupTargetsOptional()
  const start = useStartDatabase()
  const [picked, setPicked] = useState<string | null>(null)
  const [typed, setTyped] = useState('')
  const [step, setStep] = useState<RetireStep | null>(null)
  const [outcome, setOutcome] = useState<RetireOutcome | null>(null)
  const [startResult, setStartResult] = useState<StartResult | null>(null)
  const abort = useRef<AbortController | null>(null)
  // Leaving the page must not stop a database later on.
  useEffect(() => () => abort.current?.abort(), [])

  const { name } = database
  const list = targets.data ?? []
  const own = list.find((x) => x.id === database.backup_target_id)
  const targetId =
    picked ?? own?.id ?? (list.length === 1 ? list[0]?.id : undefined) ?? ''
  const running = step !== null && outcome === null
  const stopped =
    outcome?.kind === 'stopped' ||
    (outcome?.kind === 'unclear' && outcome.state === 'stopped')

  const reload = () => {
    void queryClient.invalidateQueries({
      queryKey: unusedReportQueryOptions().queryKey,
    })
    void queryClient.invalidateQueries({ queryKey: databaseKeys.all })
  }

  const close = () => {
    // The stop request cannot be taken back, so its answer is waited for.
    if (running && step === 'stop') return
    abort.current?.abort()
    onClose()
  }

  const run = async () => {
    const controller = new AbortController()
    abort.current = controller
    const result = await retireDatabase({
      database,
      targetId,
      signal: controller.signal,
      onStep: setStep,
    })
    setOutcome(result)
    reload()
  }

  const startAgain = async () => {
    setStartResult(null)
    try {
      const res = await start.mutateAsync(name)
      setStartResult(
        res.suspended ? { kind: 'failed', detail: '' } : { kind: 'started' },
      )
    } catch (err) {
      setStartResult(
        isRefusal(err)
          ? { kind: 'failed', detail: err.message }
          : { kind: 'unclear', state: await readDatabaseState(name) },
      )
    }
    reload()
  }

  const stepLabel: Record<RetireStep, string> = {
    check: t('unused.databases.step.check'),
    backup: t('unused.databases.step.backup'),
    pin: t('unused.databases.step.pin'),
    stop: t('unused.databases.step.stop'),
  }
  const stateLabel: Record<DatabaseState, string> = {
    stopped: t('unused.databases.state.stopped'),
    running: t('unused.databases.state.running'),
    unknown: t('unused.databases.state.unknown'),
  }

  const outcomeText = (o: RetireOutcome): string => {
    switch (o.kind) {
      case 'stopped':
        return t('unused.databases.result.stopped', {
          name,
          backup: o.backupId,
        })
      case 'changed':
        return t('unused.databases.result.changed', { detail: o.detail })
      case 'unclear':
        return t('unused.databases.result.unclear', {
          state: stateLabel[o.state],
          backup: o.backupId,
        })
      case 'cancelled':
        return ''
      case 'notStopped': {
        const why =
          o.cause === 'timeout'
            ? t('unused.databases.result.timeout')
            : o.cause === 'notSuspended'
              ? t('unused.databases.result.notSuspended')
              : o.cause === 'backupFailed'
                ? t('unused.databases.result.backupFailed', {
                    detail: o.detail,
                  })
                : o.detail
        return [
          t('unused.databases.result.notStopped', {
            step: stepLabel[o.step],
          }),
          why,
          o.backupId
            ? t(
                o.step === 'backup'
                  ? 'unused.databases.result.backupStarted'
                  : 'unused.databases.result.backupKept',
                { backup: o.backupId },
              )
            : '',
          o.step === 'pin' ? t('unused.databases.result.notPinned') : '',
        ]
          .filter(Boolean)
          .join(' ')
      }
    }
  }

  const startText = (r: StartResult): string => {
    switch (r.kind) {
      case 'started':
        return t('unused.databases.start.started', { name })
      case 'failed':
        return t('unused.databases.start.failed', { detail: r.detail })
      case 'unclear':
        return t('unused.databases.start.unclear', {
          state: stateLabel[r.state],
        })
    }
  }

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) close()
      }}
      keepOpenOnOutsidePress
      focusBody
      size="md"
      title={t('unused.databases.dialog.title', { name })}
      subtitle={`${database.engine} ${database.version}`}
    >
      <div className="space-y-3">
        <p>{database.why}</p>
        <ul className="list-disc space-y-1 pl-5 text-muted-foreground">
          <li>{t('unused.databases.dialog.nothingDeleted')}</li>
          {database.backup_schedule ? (
            <li>
              {t('unused.databases.dialog.schedule', {
                schedule: database.backup_schedule,
              })}
            </li>
          ) : null}
          <li>
            {t('unused.databases.dialog.blindSpot', {
              count: database.quiet_days,
            })}
          </li>
        </ul>

        {step === null ? (
          <>
            {targets.isPending ? (
              <p role="status">{t('unused.databases.dialog.loading')}</p>
            ) : targets.error ? (
              <p role="alert" className="text-destructive">
                {t('unused.databases.dialog.targetError', {
                  message: targets.error.message,
                })}{' '}
                <Button
                  size="xs"
                  variant="outline"
                  onClick={() => void targets.refetch()}
                >
                  {t('retry')}
                </Button>
              </p>
            ) : list.length === 0 ? (
              <p role="alert">
                {t('unused.databases.dialog.noTarget')}{' '}
                <Link
                  to="/settings/backup-targets"
                  className="font-medium underline underline-offset-4"
                >
                  {t('unused.databases.dialog.addTarget')}
                </Link>
              </p>
            ) : (
              <div className="grid items-center gap-2 sm:grid-cols-[10rem_minmax(0,1fr)]">
                <Label htmlFor={`${id}-target`}>
                  {t('unused.databases.dialog.target')}
                </Label>
                <NativeSelect
                  id={`${id}-target`}
                  value={targetId}
                  onChange={(e) => {
                    setPicked(e.target.value)
                  }}
                >
                  <option value="" disabled>
                    {t('unused.databases.dialog.pickTarget')}
                  </option>
                  {list.map((x) => (
                    <option key={x.id} value={x.id}>
                      {x.name}
                    </option>
                  ))}
                </NativeSelect>
              </div>
            )}
            <div className="grid items-center gap-2 sm:grid-cols-[10rem_minmax(0,1fr)]">
              <Label htmlFor={`${id}-name`}>
                {t('unused.databases.dialog.typeName', { name })}
              </Label>
              <Input
                id={`${id}-name`}
                value={typed}
                autoComplete="off"
                onChange={(e) => {
                  setTyped(e.target.value)
                }}
              />
            </div>
          </>
        ) : (
          <ol
            aria-label={t('unused.databases.dialog.progress')}
            className="space-y-1"
          >
            {STEPS.map((s) => (
              <li
                key={s}
                aria-current={running && s === step ? 'step' : undefined}
                className={
                  running && s === step
                    ? 'font-medium'
                    : 'text-muted-foreground'
                }
              >
                {stepLabel[s]}
              </li>
            ))}
          </ol>
        )}

        <div role="status" className="space-y-2 [overflow-wrap:anywhere]">
          {outcome ? <p>{outcomeText(outcome)}</p> : null}
          {startResult ? <p>{startText(startResult)}</p> : null}
        </div>
      </div>

      <ModalFooter
        status={running ? t('unused.databases.dialog.keepOpen') : undefined}
      >
        <Button
          variant="outline"
          disabled={running && step === 'stop'}
          onClick={close}
        >
          {outcome
            ? t('unused.databases.dialog.close')
            : t('unused.databases.dialog.cancel')}
        </Button>
        {step === null ? (
          <Button
            disabled={typed !== name || targetId === ''}
            onClick={() => void run()}
          >
            {t('unused.databases.action')}
          </Button>
        ) : null}
        {stopped && startResult?.kind !== 'started' ? (
          <Button disabled={start.isPending} onClick={() => void startAgain()}>
            {t('unused.databases.start.action')}
          </Button>
        ) : null}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 90adba1e2a81
