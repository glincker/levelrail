import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { RelativeTime } from '@/components/kit/RelativeTime'
import { Link } from '@tanstack/react-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Display } from '@/components/ui/typography'
import { Skeleton } from '@/components/ui/skeleton'
import { useBackupReadiness } from '../../queries/backupReadiness'
import { useBackupCoverage } from '../../queries/backupCoverage'
import type { BackupCoverage } from '../../types/backupCoverage'
import {
  DatabaseBackupNow,
  ProtectButton,
  ProveRestoreButton,
  VolumeBackupNow,
} from './CoverageRowActions'
import { nextStep } from './readinessNextStep'
import { ProtectPlanDialog } from './ProtectPlanDialog'
import type {
  ReadinessResource,
  ReadinessVerdict,
} from '../../types/backupReadiness'
import { TruncatedText } from '@/components/ui/TruncatedText'

const COLLAPSED_ROWS = 5

const VERDICT_BADGE = {
  ready: 'success',
  at_risk: 'warning',
  not_ready: 'destructive',
  unknown: 'muted',
} as const

function VerdictBadge({ verdict }: { verdict: ReadinessVerdict }) {
  const { t } = useTranslation('backups')
  return (
    <Badge variant={VERDICT_BADGE[verdict]}>
      {t(`readiness.verdict.${verdict}`)}
    </Badge>
  )
}

function useLossWindow() {
  const { t } = useTranslation('backups')
  return (seconds: number | undefined) => {
    if (seconds === undefined) return t('readiness.window.unknown')
    const hours = Math.floor(seconds / 3600)
    if (hours < 1) {
      return t('readiness.window.minutes', { count: Math.floor(seconds / 60) })
    }
    if (hours < 48) return t('readiness.window.hours', { count: hours })
    return t('readiness.window.days', { count: Math.floor(hours / 24) })
  }
}

function RowAction({
  row,
  coverage,
}: {
  row: ReadinessResource
  coverage: BackupCoverage
}) {
  const { t } = useTranslation('backups')
  const covered = coverage.resources.find(
    (c) =>
      c.kind === row.kind &&
      c.name === row.name &&
      (c.app_name ?? '') === (row.app_name ?? ''),
  )
  if (!covered) return null
  const step = nextStep(
    row.reasons.map((r) => r.code),
    coverage.targets.length > 0,
  )
  switch (step) {
    case 'schedule':
      return (
        <ProtectButton
          row={covered}
          targets={coverage.targets}
          onNeedTarget={() => undefined}
        />
      )
    case 'backup':
      return row.kind === 'volume' ? (
        <VolumeBackupNow row={covered} />
      ) : (
        <DatabaseBackupNow row={covered} />
      )
    case 'drill':
      return <ProveRestoreButton row={covered} />
    case 'target':
      return (
        <Button
          size="sm"
          variant="outline"
          render={<Link to="/settings/backup-targets" />}
          nativeButton={false}
        >
          {coverage.targets.some((target) => target.id !== covered.target_id)
            ? t('readiness.useOtherTarget')
            : t('readiness.addTarget')}
        </Button>
      )
    default:
      return null
  }
}

function ReadinessRow({
  row,
  coverage,
}: {
  row: ReadinessResource
  coverage: BackupCoverage | undefined
}) {
  const { t } = useTranslation('backups')
  const lossWindow = useLossWindow()
  return (
    <li className="flex flex-wrap items-baseline gap-x-3 gap-y-1 py-2">
      <VerdictBadge verdict={row.verdict} />
      <TruncatedText
        as="span"
        text={
          row.kind === 'volume' ? `${row.app_name ?? ''}/${row.name}` : row.name
        }
        className="min-w-0 truncate text-sm font-medium"
      />
      <span className="text-xs text-muted-foreground">
        {t('readiness.lossWindow', {
          window: lossWindow(row.loss_window_seconds),
        })}
      </span>
      <span className="text-xs text-muted-foreground">
        {t('readinessCopy.localWindow', {
          window: lossWindow(row.local_loss_window_seconds),
        })}
      </span>
      <span className="text-xs text-muted-foreground">
        {t('readinessCopy.copyLag', {
          window: lossWindow(row.copy_lag_seconds),
        })}
      </span>
      {(
        [
          ['readiness.latestBackup', row.latest_backup_at],
          ['readiness.offBoxBackup', row.off_box_backup_at],
        ] as const
      ).map(([key, at]) =>
        at ? (
          <span key={key} className="text-xs text-muted-foreground">
            {t(key)} <RelativeTime at={at} />
          </span>
        ) : null,
      )}
      {coverage ? (
        <span className="ml-auto self-center">
          <RowAction row={row} coverage={coverage} />
        </span>
      ) : null}
      {row.reasons.length > 0 ? (
        <span className="basis-full text-xs text-muted-foreground">
          {row.reasons
            .map((r) =>
              t(`readiness.reason.${r.code}`, { defaultValue: r.text }),
            )
            .join(' · ')}
        </span>
      ) : null}
    </li>
  )
}

/** ReadinessSection answers "could you recover today" above the coverage list. */
export function ReadinessSection() {
  const { t } = useTranslation('backups')
  const readiness = useBackupReadiness()
  const coverage = useBackupCoverage().data
  const lossWindow = useLossWindow()
  const [expanded, setExpanded] = useState(false)
  const [fixing, setFixing] = useState(false)
  const data = readiness.data

  if (readiness.isError) {
    return (
      <LoadError
        error={readiness.error}
        onRetry={() => void readiness.refetch()}
      />
    )
  }
  if (!data) return <Skeleton className="h-24 w-full" />

  const pending = data.resources.filter((r) => r.verdict !== 'ready')
  const shown = expanded ? pending : pending.slice(0, COLLAPSED_ROWS)

  return (
    <section
      className="space-y-2 rounded-lg border border-border bg-card p-4"
      aria-labelledby="readiness-title"
    >
      <div className="flex flex-wrap items-center gap-3">
        <Display as="h2" size="section" id="readiness-title">
          {t('readiness.title')}
        </Display>
        <VerdictBadge verdict={data.verdict} />
        {pending.length > 0 ? (
          <Button
            size="sm"
            variant="outline"
            className="ml-auto"
            onClick={() => {
              setFixing(true)
            }}
          >
            {t('readiness.protect.open')}
          </Button>
        ) : null}
      </div>
      {fixing ? (
        <ProtectPlanDialog
          onClose={() => {
            setFixing(false)
          }}
        />
      ) : null}
      <p className="text-sm text-muted-foreground">
        {t('readiness.counts', {
          ready: data.summary.ready,
          total: data.summary.total,
        })}{' '}
        {t('readiness.worstWindow', {
          window: lossWindow(data.summary.worst_loss_window_seconds),
        })}{' '}
        {data.summary.without_loss_window > 0
          ? t('readiness.noWindow', {
              count: data.summary.without_loss_window,
            })
          : null}
      </p>
      {shown.length > 0 ? (
        <ul className="divide-y divide-border">
          {shown.map((row) => (
            <ReadinessRow
              key={`${row.kind}/${row.app_name ?? ''}/${row.name}`}
              row={row}
              coverage={coverage}
            />
          ))}
        </ul>
      ) : null}
      {pending.length > COLLAPSED_ROWS ? (
        <Button
          size="sm"
          variant="ghost"
          aria-expanded={expanded}
          onClick={() => {
            setExpanded((v) => !v)
          }}
        >
          {expanded
            ? t('readiness.showFewer')
            : t('readiness.showAll', { count: pending.length })}
        </Button>
      ) : null}
    </section>
  )
}

// ref: cc364c949565
