import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { PlayGlassIcon } from '@thesvg/ui-react'
import { HelpLink } from '@/components/HelpLink'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useRootAnswer } from '@/hooks/useIsRoot'
import { ApiError } from '@/lib/apiError'
import { formatDateTime } from '@/lib/formatDate'
import { formatSize } from '@/lib/format'
import { formatSpan, rehearsalFix } from '@/lib/rehearsal'
import {
  useControlPlaneRestorePlan,
  useRecoveryRehearsal,
  useRunControlPlaneDrBackup,
  useStartRecoveryRehearsal,
  type ControlPlaneDr,
  type RecoveryRehearsal,
  type RehearsalStep,
} from '../../queries/controlPlaneDr'
import { RehearsalHistory } from './RehearsalHistory'

const REASON_KEYS = new Set([
  'not_configured',
  'no_backup',
  'backup_damaged',
  'newer_schema',
  'drill_key_missing',
  'drill_key_wrong',
  'resources_blocked',
  'busy',
  'timed_out',
  'unsupported',
  'could_not_run',
])

const STEP_VARIANT = {
  pass: 'success',
  partial: 'warning',
  fail: 'destructive',
  skipped: 'muted',
} as const

function StepFix({
  reason,
  status,
  settingsId,
}: {
  reason: string | undefined
  status: ControlPlaneDr
  settingsId: string
}) {
  const { t } = useTranslation('recoveryRehearsal')
  const backup = useRunControlPlaneDrBackup()
  switch (rehearsalFix(reason)) {
    case 'destination':
      return (
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            document.getElementById(settingsId)?.focus()
          }}
        >
          {t('fix.destination')}
        </Button>
      )
    case 'backup':
      return (
        <Button
          size="sm"
          variant="outline"
          writeAction
          disabled={
            backup.isPending || status.backup_running || !status.configured
          }
          onClick={() => {
            backup.mutate(undefined, {
              onSuccess: () => {
                toast.add({ title: t('backupStarted'), type: 'success' })
              },
              onError: (e) => {
                toast.add({ title: e.message, type: 'error' })
              },
            })
          }}
        >
          {t('fix.backup')}
        </Button>
      )
    case 'key':
      return (
        <HelpLink
          variant="inline"
          path="/disaster-recovery#restore-drills"
          label={t('fix.key')}
        />
      )
    case 'gaps':
      return (
        <Button size="sm" variant="outline" render={<Link to="/backups" />}>
          {t('fix.gaps')}
        </Button>
      )
    case 'update':
      return (
        <Button
          size="sm"
          variant="outline"
          render={<Link to="/settings/updates" />}
        >
          {t('fix.update')}
        </Button>
      )
    default:
      return null
  }
}

function StepRow({
  step,
  status,
  settingsId,
}: {
  step: RehearsalStep
  status: ControlPlaneDr
  settingsId: string
}) {
  const { t } = useTranslation('recoveryRehearsal')
  // A pass with a reason was only checked in part, so it never looks like a full pass.
  const state = step.status === 'pass' && step.reason ? 'partial' : step.status
  const text =
    step.reason !== undefined && REASON_KEYS.has(step.reason)
      ? t(`reason.${step.reason}`)
      : step.detail
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
      <div className="min-w-0 flex-1 basis-60">
        <p className="font-medium">
          {t(`step.${step.name}`, { defaultValue: step.name })}
        </p>
        {text ? (
          <p className="text-xs wrap-break-word text-muted-foreground">
            {text}
          </p>
        ) : null}
      </div>
      <div className="flex items-center gap-2">
        <StepFix reason={step.reason} status={status} settingsId={settingsId} />
        <span className="text-xs text-muted-foreground tabular-nums">
          {formatSpan(step.duration_ms / 1000)}
        </span>
        <Badge variant={STEP_VARIANT[state]}>{t(`stepState.${state}`)}</Badge>
      </div>
    </li>
  )
}

function Measured({
  label,
  seconds,
  target,
  met,
}: {
  label: string
  seconds: number | undefined
  target: number | undefined
  met: boolean | undefined
}) {
  const { t } = useTranslation('recoveryRehearsal')
  return (
    <div className="space-y-1 rounded-lg border border-border p-3">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="flex flex-wrap items-center gap-2">
        <span className="text-lg font-medium tabular-nums">
          {seconds === undefined ? t('measured.none') : formatSpan(seconds)}
        </span>
        <span className="text-xs text-muted-foreground">
          {target
            ? t('measured.target', { target: formatSpan(target) })
            : t('measured.noTarget')}
        </span>
        {met === undefined ? null : (
          <Badge variant={met ? 'success' : 'destructive'}>
            {met ? t('measured.met') : t('measured.missed')}
          </Badge>
        )}
      </dd>
    </div>
  )
}

function Progress({
  run,
  status,
  settingsId,
}: {
  run: RecoveryRehearsal | undefined
  status: ControlPlaneDr
  settingsId: string
}) {
  const { t } = useTranslation('recoveryRehearsal')
  if (!run) return null
  return (
    <div role="status" className="space-y-1">
      <p className="text-sm">
        {t('running', { when: formatDateTime(new Date(run.started_at)) })}
      </p>
      {run.current_step ? (
        <p className="text-sm text-muted-foreground">
          {t('runningStep', {
            step: t(`step.${run.current_step}`, {
              defaultValue: run.current_step,
            }),
          })}
        </p>
      ) : null}
      <ul className="divide-y divide-border">
        {run.steps.map((s) => (
          <StepRow
            key={s.name}
            step={s}
            status={status}
            settingsId={settingsId}
          />
        ))}
      </ul>
    </div>
  )
}

function Result({
  run,
  status,
  settingsId,
}: {
  run: RecoveryRehearsal
  status: ControlPlaneDr
  settingsId: string
}) {
  const { t } = useTranslation('recoveryRehearsal')
  return (
    <div className="space-y-3">
      <p className="flex flex-wrap items-center gap-2 text-sm">
        {t('lastRun', { when: formatDateTime(new Date(run.finished_at)) })}
        <Badge variant={run.state === 'passed' ? 'success' : 'destructive'}>
          {t(`state.${run.state}`)}
        </Badge>
      </p>
      <dl className="grid gap-2 sm:grid-cols-2">
        <Measured
          label={t('measured.rto')}
          seconds={run.measured_rto_seconds}
          target={run.target_rto_seconds}
          met={run.rto_met}
        />
        <Measured
          label={t('measured.rpo')}
          seconds={run.measured_rpo_seconds}
          target={run.target_rpo_seconds}
          met={run.rpo_met}
        />
      </dl>
      <ul className="divide-y divide-border">
        {run.steps.map((s) => (
          <StepRow
            key={s.name}
            step={s}
            status={status}
            settingsId={settingsId}
          />
        ))}
      </ul>
    </div>
  )
}

export function RehearsalPanel({
  status,
  settingsId,
}: {
  status: ControlPlaneDr
  /** Id of the focusable backup settings, where a missing destination is fixed. */
  settingsId: string
}) {
  const { t } = useTranslation('recoveryRehearsal')
  const { root } = useRootAnswer()
  const { data, error, refetch } = useRecoveryRehearsal()
  const start = useStartRecoveryRehearsal()
  const plan = useControlPlaneRestorePlan(status.configured)
  const [confirming, setConfirming] = useState(false)

  if (!data) {
    // 501 has no store and 403 is a caller who may not read it, such as a demo visitor.
    const hidden =
      error === null ||
      (error instanceof ApiError &&
        (error.status === 501 || error.status === 403))
    if (hidden) return null
    return (
      <Banner
        variant="warning"
        title={t('loadFailed', { message: error.message })}
      >
        <Button size="sm" variant="outline" onClick={() => void refetch()}>
          {t('retry')}
        </Button>
      </Banner>
    )
  }

  const size = plan.data?.backup?.size_bytes
  const interrupted = data.current?.state === 'interrupted'
  const everRan = data.report !== undefined || interrupted

  return (
    <section
      className="space-y-4 border-t border-border pt-4"
      aria-label={t('title')}
    >
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-60">
          <h3 className="text-sm font-medium">{t('title')}</h3>
          <p className="text-xs text-muted-foreground">{t('description')}</p>
          {root === false ? (
            <p className="text-xs text-muted-foreground">{t('rootOnly')}</p>
          ) : null}
          {root && !status.configured ? (
            <p className="text-xs text-muted-foreground">
              {t('notConfigured')}
            </p>
          ) : null}
        </div>
        {root ? (
          <Button
            size="sm"
            writeAction
            disabled={data.running || start.isPending || !status.configured}
            onClick={() => {
              start.reset()
              setConfirming(true)
            }}
          >
            <PlayGlassIcon className="size-5" aria-hidden="true" />
            {everRan ? t('runAgain') : t('run')}
          </Button>
        ) : null}
      </div>

      {interrupted ? (
        <Banner variant="warning" title={t('interruptedTitle')}>
          <p className="text-sm">{t('interruptedBody')}</p>
        </Banner>
      ) : null}

      {data.running ? (
        <Progress run={data.current} status={status} settingsId={settingsId} />
      ) : null}

      {!data.running && data.report ? (
        <Result run={data.report} status={status} settingsId={settingsId} />
      ) : null}

      {!data.running && !everRan ? (
        <p className="text-sm text-muted-foreground">{t('never')}</p>
      ) : null}

      <RehearsalHistory runs={data.history ?? []} />

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('confirm.title')}
        consequences={[
          size
            ? t('confirm.downloadSize', { size: formatSize(size) })
            : t('confirm.download'),
          t('confirm.safe'),
          t('confirm.time'),
        ]}
        confirmLabel={t('run')}
        pendingLabel={t('starting')}
        pending={start.isPending}
        error={start.error?.message ?? null}
        onConfirm={() => {
          start.mutate(undefined, {
            onSuccess: (res) => {
              setConfirming(false)
              toast.add({
                title: res.started ? t('started') : t('alreadyRunning'),
                type: res.started ? 'success' : 'info',
              })
            },
          })
        }}
      />
    </section>
  )
}

// ref: 9277d36d55c7
