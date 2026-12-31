import { lazy, Suspense } from 'react'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { PlayGlassIcon, ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { SettingsSection } from './settingsKit/SettingsSection'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { formatAge } from '../lib/format'
import {
  useControlPlaneDr,
  useRunControlPlaneDrBackup,
  useRunControlPlaneDrDrill,
  type ControlPlaneDrCopy,
  type ControlPlaneDrDrill,
  type ControlPlaneDrReplica,
} from '../queries/controlPlaneDr'
import { ControlPlaneDrChecklistView } from './ControlPlaneDrChecklist'
import { ControlPlaneDrEscrow } from './ControlPlaneDrEscrow'
import { ControlPlaneDrOffsite } from './ControlPlaneDrOffsite'
import { ControlPlaneDrRestore } from './ControlPlaneDrRestore'
import { ControlPlaneDrSettings } from './ControlPlaneDrSettings'
import { formatDateTime } from '@/lib/formatDate'

const RehearsalPanel = lazy(() =>
  import('./recovery/RehearsalPanel').then((m) => ({
    default: m.RehearsalPanel,
  })),
)

const SETTINGS_ID = 'control-plane-dr-settings'

function drillSummary(
  d: ControlPlaneDrDrill,
  t: TFunction<'settings'>,
): string {
  if (d.at === undefined) return t('drCard.neverRun')
  const when = formatAge(d.at)
  if (!d.ok) return t('drCard.failed', { when, detail: d.detail })
  if (d.partial) return t('drCard.passedPartial', { when })
  return t('drCard.passed', {
    when,
    seconds: Math.max(1, Math.round(d.duration_ms / 1000)),
  })
}

function formatSeconds(seconds: number): string {
  if (seconds < 120) return `${String(seconds)}s`
  if (seconds < 7200) return `${String(Math.round(seconds / 60))}m`
  return `${String(Math.round(seconds / 3600))}h`
}

function copySummary(c: ControlPlaneDrCopy, t: TFunction<'settings'>): string {
  const name = c.target_name ?? c.target_id
  if (c.behind) {
    return t('drCard.copyBehind', { name, lag: formatSeconds(c.lag_seconds) })
  }
  if (c.last_at === undefined) return t('drCard.copyNever', { name })
  return t('drCard.copySummary', { name, when: formatAge(c.last_at) })
}

function replicaSummary(
  r: ControlPlaneDrReplica,
  t: TFunction<'controlPlaneReplica'>,
): string {
  const parts: string[] = []
  parts.push(
    r.last_ship_at === undefined
      ? t('neverShipped', { seconds: r.interval_seconds })
      : t('summary', {
          seconds: r.interval_seconds,
          age: formatAge(r.last_ship_at),
          kb: Math.round((r.last_size_bytes ?? 0) / 1024),
          ms: r.last_ship_ms ?? 0,
        }),
  )
  if (r.pending_since !== undefined) {
    parts.push(t('pending', { age: formatAge(r.pending_since) }))
  }
  if (r.last_error) parts.push(t('error', { message: r.last_error }))
  return parts.join('; ')
}

export function ControlPlaneDrCard() {
  const { t } = useTranslation('settings')
  const { t: tr } = useTranslation('controlPlaneReplica')
  const { t: ts } = useTranslation('settingsSections')
  const { data: status, isLoading, isError } = useControlPlaneDr()
  const run = useRunControlPlaneDrBackup()
  const drill = useRunControlPlaneDrDrill()

  // Returns 501 when there is no master key and 403 for a non-root session.
  if (isLoading || isError || !status) {
    return null
  }

  const start = (mutate: typeof run.mutate, label: string) => {
    mutate(undefined, {
      onSuccess: () => {
        toast.add({
          title: t('drCard.started', { label }),
          type: 'success',
        })
      },
      onError: (e) => {
        toast.add({ title: e.message, type: 'error' })
      },
    })
  }

  return (
    <SettingsSection
      id="offbox"
      icon={
        <ShieldCheckGlassIcon
          size="1.4em"
          aria-hidden="true"
          className="text-tone-success"
        />
      }
      title={t('drCard.title')}
      description={t('drCard.description')}
      summary={ts(
        status.enabled
          ? 'controlPlaneBackupPage.sections.offbox.summaryOn'
          : 'controlPlaneBackupPage.sections.offbox.summaryOff',
      )}
      keywords={ts('controlPlaneBackupPage.sections.offbox.keywords')}
      modified={status.enabled}
      attention={
        status.configured && status.escrow_acked_at === undefined
          ? {
              label: ts(
                'controlPlaneBackupPage.sections.offbox.keyUnconfirmed',
              ),
            }
          : undefined
      }
      persistentActions
      actions={
        <div className="flex gap-2">
          <Button
            size="sm"
            disabled={
              run.isPending || status.backup_running || !status.configured
            }
            onClick={() => {
              start(run.mutate, t('drCard.labelBackup'))
            }}
          >
            <PlayGlassIcon className="size-5" aria-hidden="true" />
            {status.backup_running ? t('drCard.backingUp') : t('drCard.runNow')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={
              drill.isPending || status.drill_running || !status.configured
            }
            onClick={() => {
              start(drill.mutate, t('drCard.labelDrill'))
            }}
          >
            {status.drill_running
              ? t('drCard.runningDrill')
              : t('drCard.runDrill')}
          </Button>
        </div>
      }
    >
      <div className="space-y-5 p-4">
        {status.warnings.length > 0 ? (
          <div className="space-y-2" aria-label={t('drCard.warnings')}>
            {status.warnings.map((w) => (
              <Banner key={w.code} variant="warning" title={w.message} />
            ))}
          </div>
        ) : null}

        <ControlPlaneDrChecklistView checklist={status.checklist} />

        <dl className="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-[auto_1fr]">
          {status.readiness ? (
            <>
              <dt className="text-muted-foreground">{tr('readiness.label')}</dt>
              <dd>{tr(`readiness.${status.readiness}`)}</dd>
            </>
          ) : null}
          <dt className="text-muted-foreground">{t('drCard.lastBackup')}</dt>
          <dd>
            {status.last_backup_at !== undefined
              ? formatAge(status.last_backup_at)
              : t('drCard.never')}
            {status.next_backup_at !== undefined
              ? `, ${t('drCard.nextBackup', { when: formatDateTime(new Date(status.next_backup_at)) })}`
              : ''}
          </dd>
          {status.replica ? (
            <>
              <dt className="text-muted-foreground">{tr('label')}</dt>
              <dd>{replicaSummary(status.replica, tr)}</dd>
            </>
          ) : null}
          <dt className="text-muted-foreground">{t('drCard.lastDrill')}</dt>
          <dd>{drillSummary(status.last_drill, t)}</dd>
          {status.copy ? (
            <>
              <dt className="text-muted-foreground">
                {t('drCard.secondCopy')}
              </dt>
              <dd>{copySummary(status.copy, t)}</dd>
            </>
          ) : null}
          <dt className="text-muted-foreground">{t('drCard.drillIdentity')}</dt>
          <dd>
            {status.drill_identity_configured
              ? t('drCard.identityConfigured')
              : t('drCard.identityMissing')}
          </dd>
        </dl>

        <Suspense fallback={<div className="min-h-24" />}>
          <RehearsalPanel status={status} settingsId={SETTINGS_ID} />
        </Suspense>

        <ControlPlaneDrEscrow status={status} />

        {status.configured ? <ControlPlaneDrOffsite /> : null}

        <ControlPlaneDrRestore configured={status.configured} />

        <div
          id={SETTINGS_ID}
          tabIndex={-1}
          className="scroll-mt-24 border-t border-border pt-4 outline-none"
        >
          <ControlPlaneDrSettings
            key={`${status.copy?.target_id ?? ''}|${String(status.include_certs)}|${status.target_id}|${status.recipients.join(',')}|${status.enabled}`}
            status={status}
          />
        </div>
      </div>
    </SettingsSection>
  )
}
