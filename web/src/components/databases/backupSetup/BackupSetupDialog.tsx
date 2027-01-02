import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { CronPreview } from '../../CronPreview'
import { parseCron } from '../../../lib/cronNext'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  LoaderCircleGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { formatBytes } from '../../../lib/format'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { databaseUpgradeKeys } from '../../../queries/databaseUpgrades'
import { BackupTargetSetup } from './BackupTargetSetup'
import { LossChoicePicker } from '../../backups/LossChoicePicker'
import {
  LOSS_CRON,
  minutesBlock,
  recoveryFor,
  type Loss,
} from '../../backups/lossChoice'
import { useBackupCoverage } from '../../../queries/backupCoverage'
import {
  useEnableOplogCapture,
  useOplogCapture,
} from '../../../queries/oplogCapture'
import { usePITRStatus, useSetBaseBackupSchedule } from '../../../queries/pitr'
import { useBackupTargetsOptional } from '../../../queries/backupTargets'
import {
  useBackupHistory,
  useTriggerBackup,
  waitForBackup,
} from '../../../queries/backupHistory'
import { useBackupHealth } from '../../../queries/backupProtection'
import { useSetDatabaseBackupSchedule } from '../../../queries/databases'
import type { DatabaseResource } from '../../../types/databaseDetail'
import {
  canSubmitStep,
  drillState,
  isTerminal,
  parseRetain,
} from './backupSetupHelpers'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'

type Step = 'target' | 'schedule' | 'retention' | 'run'

const STEPS: Step[] = ['target', 'schedule', 'retention', 'run']
const DEFAULT_RETAIN = 7
const HOURLY_RETAIN = 24
const WEEKLY_CRON = '0 3 * * 0'

function DrillStatus({ database }: { database: string }) {
  const { t } = useTranslation('databases')
  const health = useBackupHealth()
  const resource = health.data?.resources.find(
    (r) => r.kind === 'database' && r.resource_name === database,
  )
  if (health.isError && !health.data) {
    return (
      <LoadError error={health.error} onRetry={() => void health.refetch()} />
    )
  }
  const state = drillState(resource?.last_drill)
  const Icon =
    state === 'passed'
      ? ShieldCheckGlassIcon
      : state === 'failed'
        ? CircleAlertGlassIcon
        : LoaderCircleGlassIcon
  return (
    <p
      className="flex items-center gap-2 rounded-md border border-border bg-muted/30 px-3 py-2 text-xs text-muted-foreground"
      data-testid="drill-status"
    >
      <Icon className="size-5 shrink-0" aria-hidden="true" />
      {t(`backupSetup.drill.${state}`)}
    </p>
  )
}

function RunStep({
  database,
  started,
}: {
  database: string
  started: boolean
}) {
  const { t } = useTranslation('databases')
  const history = useBackupHistory(database)
  const latest = started ? history.data?.[0] : undefined
  if (started && history.isError && !history.data) {
    return (
      <LoadError error={history.error} onRetry={() => void history.refetch()} />
    )
  }
  if (!started || !latest || latest.status === 'running') {
    return (
      <p className="flex items-center gap-2 text-sm text-foreground">
        <LevelrailLoader size="row" decorative />
        {t('backupSetup.run.progress')}
      </p>
    )
  }
  if (latest.status !== 'succeeded') {
    return (
      <p
        className="flex items-start gap-2 text-sm text-destructive"
        role="alert"
      >
        <CircleAlertGlassIcon
          className="mt-0.5 size-5 text-tone-danger"
          aria-hidden="true"
        />
        {t('backupSetup.run.failed', { error: latest.error ?? '' })}
      </p>
    )
  }
  return (
    <p className="flex items-center gap-2 text-sm text-foreground">
      <CircleCheckGlassIcon
        className="size-5 text-success"
        aria-hidden="true"
      />
      {t('backupSetup.run.done', {
        size: formatBytes(latest.size_bytes ?? 0),
      })}
    </p>
  )
}

export function BackupSetupDialog({
  database,
  open,
  onOpenChange,
}: {
  database: DatabaseResource
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation(['databases', 'formChecks', 'oplog'])
  const targetList = useBackupTargetsOptional()
  const targets = targetList.data ?? []
  const queryClient = useQueryClient()
  const [adding, setAdding] = useState(false)
  const setSchedule = useSetDatabaseBackupSchedule()
  const trigger = useTriggerBackup(database.name)
  const history = useBackupHistory(database.name)
  const [step, setStep] = useState<Step>('target')
  const [targetId, setTargetId] = useState(targets[0]?.id ?? '')
  const [choice, setChoice] = useState<Loss | 'custom'>('day')
  const [custom, setCustom] = useState(WEEKLY_CRON)
  const [typedRetain, setRetain] = useState<string | null>(null)
  const [started, setStarted] = useState(false)
  const coverage = useBackupCoverage()
  const basePitr = useSetBaseBackupSchedule(database.name)
  const oplog = useEnableOplogCapture(database.name)
  const usesOplog = recoveryFor(database.engine) === 'oplog'
  const capture = useOplogCapture(database.name, open && usesOplog)

  const effectiveTarget = targetId || targets[0]?.id || ''
  const blocked = minutesBlock(
    database.engine,
    database.node_is_local !== false,
    targets.find((x) => x.id === effectiveTarget)?.provider,
  )
  const picked = choice === 'minutes' && blocked ? 'hour' : choice
  const cron = picked === 'custom' ? custom.trim() : LOSS_CRON[picked]
  const retain =
    typedRetain ??
    String(
      picked === 'hour'
        ? HOURLY_RETAIN
        : coverage.data?.defaults.retain || DEFAULT_RETAIN,
    )
  const lastSize = history.data?.find(
    (r) => r.status === 'succeeded',
  )?.size_bytes
  const values = { targetId: effectiveTarget, cron, retain }
  const pitr = usePITRStatus(
    database.name,
    open && !usesOplog && picked === 'minutes',
  )
  // Turning either on replaces the database container; unknown state counts as off.
  const restarts =
    picked === 'minutes' &&
    (usesOplog ? capture.data?.enabled : pitr.data?.enabled) !== true
  const latest = started ? history.data?.[0] : undefined
  const finished = isTerminal(latest?.status)

  function next() {
    setStep(STEPS[STEPS.indexOf(step) + 1] ?? 'run')
  }

  async function runFirst(targetId: string) {
    const record = await trigger.mutateAsync(targetId)
    setStarted(true)
    toast.add({
      title: t('backupSetup.saved', { name: database.name }),
      type: 'success',
    })
    return record
  }

  // The dump ends before the container is replaced. One mutation, so closing
  // the dialog does not drop the second half.
  const pointInTime = useMutation({
    mutationFn: async (targetId: string) => {
      const record = await runFirst(targetId)
      if (!(await waitForBackup(queryClient, database.name, record.id))) {
        throw new Error(t('backupSetup.run.backupMissing'))
      }
      if (usesOplog) {
        await oplog.mutateAsync({ target_id: targetId })
      } else {
        await basePitr.mutateAsync({ schedule: LOSS_CRON.minutes, targetId })
      }
    },
    onError: (error) => {
      toast.add({
        title: t('backupSetup.run.pointInTimeFailed', {
          error: error.message,
        }),
        type: 'error',
      })
    },
  })

  function saveAndRun() {
    const keep = parseRetain(retain)
    if (keep === null) return
    setStep('run')
    setSchedule.mutate(
      {
        name: database.name,
        targetId: effectiveTarget,
        schedule: cron,
        retain: keep,
        retainDays: database.backup_retain_days ?? 0,
      },
      {
        onSuccess: () => {
          if (picked === 'minutes') {
            pointInTime.mutate(effectiveTarget)
            return
          }
          // trigger.error already shows a refusal.
          void runFirst(effectiveTarget).catch(() => undefined)
        },
      },
    )
  }

  const runError = setSchedule.error ?? trigger.error

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          // A new target clears the blocked state on the upgrades card.
          void queryClient.invalidateQueries({
            queryKey: databaseUpgradeKeys.detail(database.name),
          })
        }
        onOpenChange(next)
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('backupSetup.title', { name: database.name })}
          </DialogTitle>
          <DialogDescription>
            {t('backupSetup.stepOf', {
              current: STEPS.indexOf(step) + 1,
              total: STEPS.length,
            })}
          </DialogDescription>
        </ModalHeader>

        <div className="min-w-0 space-y-4 overflow-y-auto">
          <DrillStatus database={database.name} />

          {step === 'target' ? (
            targetList.isError && !targetList.data ? (
              <LoadError
                error={targetList.error}
                onRetry={() => void targetList.refetch()}
              />
            ) : targets.length === 0 || adding ? (
              <BackupTargetSetup
                onCancel={
                  targets.length > 0
                    ? () => {
                        setAdding(false)
                      }
                    : undefined
                }
                onCreated={(created) => {
                  setTargetId(created.id)
                  setAdding(false)
                  setStep('schedule')
                }}
              />
            ) : (
              <fieldset className="space-y-2">
                <legend className="text-sm font-medium">
                  {t('backupSetup.target.label')}
                </legend>
                {targets.map((target) => (
                  <label
                    key={target.id}
                    className="flex cursor-pointer items-center gap-2 rounded-md border border-border px-3 py-2 text-sm"
                  >
                    <input
                      type="radio"
                      name="backup-target"
                      checked={effectiveTarget === target.id}
                      onChange={() => {
                        setTargetId(target.id)
                      }}
                    />
                    <span className="font-medium">{target.name}</span>
                    <span className="text-xs text-muted-foreground">
                      {target.bucket}
                    </span>
                  </label>
                ))}
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setAdding(true)
                  }}
                >
                  {t('backupSetup.target.connect')}
                </Button>
              </fieldset>
            )
          ) : null}

          {step === 'schedule' ? (
            <div className="space-y-3">
              <LossChoicePicker
                engine={database.engine}
                value={picked === 'custom' ? null : picked}
                onChange={setChoice}
                blocked={blocked}
              />
              <Button
                type="button"
                variant={picked === 'custom' ? 'default' : 'outline'}
                size="sm"
                aria-pressed={picked === 'custom'}
                onClick={() => {
                  setChoice('custom')
                }}
              >
                {t('backupSetup.schedule.custom')}
              </Button>
              {picked === 'custom' ? (
                <div className="space-y-1">
                  <Input
                    value={custom}
                    onChange={(e) => {
                      setCustom(e.target.value)
                    }}
                    aria-label={t('backupSetup.schedule.cronLabel')}
                    aria-invalid={!canSubmitStep('schedule', values)}
                  />
                  <p className="text-xs text-muted-foreground">
                    {t('backupSetup.schedule.cronHint')}
                  </p>
                  {custom.trim() !== '' &&
                  !canSubmitStep('schedule', values) ? (
                    <p className="text-xs text-destructive">
                      {t('formChecks:cronValues')}
                    </p>
                  ) : null}
                </div>
              ) : null}
              {cron ? (
                <CronPreview
                  cron={cron}
                  timezone={database.backup_timezone ?? ''}
                  count={3}
                />
              ) : null}
              <p className="text-xs text-muted-foreground">
                {lastSize
                  ? t('backupSetup.schedule.size', {
                      size: formatBytes(lastSize),
                    })
                  : t('backupSetup.schedule.sizeUnknown')}
              </p>
            </div>
          ) : null}

          {step === 'retention' ? (
            <label className="block space-y-1 text-sm font-medium">
              {t('backupSetup.retention.label')}
              <Input
                inputMode="numeric"
                value={retain}
                onChange={(e) => {
                  setRetain(e.target.value)
                }}
                aria-invalid={!canSubmitStep('retention', values)}
              />
              <span className="block text-xs font-normal text-muted-foreground">
                {t('backupSetup.retention.hint')}
              </span>
            </label>
          ) : null}

          {step === 'run' ? (
            <div className="space-y-2">
              {pointInTime.isPending && started ? (
                <p className="text-sm text-muted-foreground">
                  {t('backupSetup.run.pointInTimePending')}
                </p>
              ) : null}
              {pointInTime.error ? (
                <p className="text-sm text-destructive" role="alert">
                  {t('backupSetup.run.pointInTimeFailed', {
                    error: pointInTime.error.message,
                  })}
                </p>
              ) : null}
              {runError ? (
                <p className="text-sm text-destructive" role="alert">
                  {runError.message}
                </p>
              ) : (
                <RunStep database={database.name} started={started} />
              )}
            </div>
          ) : null}
        </div>

        <ModalFooter>
          {step === 'run' ? (
            <Button
              type="button"
              onClick={() => {
                onOpenChange(false)
              }}
            >
              {finished || runError
                ? t('backupSetup.close')
                : t('backupSetup.runInBackground')}
            </Button>
          ) : (
            <>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  onOpenChange(false)
                }}
              >
                {t('backupSetup.cancel')}
              </Button>
              {step === 'retention' && restarts ? (
                <ConfirmAction
                  title={t(
                    usesOplog
                      ? 'oplog:oplog.enableTitle'
                      : 'backupSetup.pointInTimeTitle',
                    { name: database.name },
                  )}
                  consequences={[t('oplog:oplog.enableRestart')]}
                  confirmLabel={t('oplog:oplog.enableConfirm')}
                  onConfirm={(close) => {
                    close()
                    saveAndRun()
                  }}
                  trigger={(openConfirm) => (
                    <Button
                      type="button"
                      disabled={!canSubmitStep('retention', values)}
                      onClick={openConfirm}
                    >
                      {t('backupSetup.saveAndRun')}
                    </Button>
                  )}
                />
              ) : step === 'retention' ? (
                <Button
                  type="button"
                  disabled={!canSubmitStep('retention', values)}
                  onClick={saveAndRun}
                >
                  {t('backupSetup.saveAndRun')}
                </Button>
              ) : (
                <Button
                  type="button"
                  disabled={
                    !canSubmitStep(step, values) ||
                    (step === 'schedule' && !parseCron(cron))
                  }
                  onClick={next}
                >
                  {t('backupSetup.next')}
                </Button>
              )}
            </>
          )}
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
