import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Display } from '@/components/ui/typography'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import {
  restoreTestSummary,
  type RestoreProofApp,
} from '../../lib/restoreTestSummary'
import { formatDate, formatSize } from '../../lib/format'
import { formatRelativeTime } from '../../lib/relativeTime'
import {
  useBackupDrills,
  useStartBackupDrill,
} from '../../queries/backupProtection'
import { useBackupPosture } from '../../queries/backupCoverage'
import type { CoverageRow, CoverageSummary } from '../../types/backupCoverage'
import { coverageHeadline, rowLabel } from './coverageHelpers'
import { useDrillRefusedTargetIds } from './drillRefusal'
import { OffServerStep } from './OffServerStep'
import { TruncatedText } from '@/components/ui/TruncatedText'

function toApps(rows: CoverageRow[]): RestoreProofApp[] {
  return rows
    .filter((r) => !r.scratch)
    .map((r) => ({
      name: rowLabel(r),
      backupCount: r.backup_count,
      lastDrillAt: r.last_drill_at,
      lastDrillStatus: r.last_drill_status,
    }))
}

function span(seconds: number | undefined): string | null {
  if (seconds === undefined) return null
  if (seconds < 90) return `${seconds}s`
  if (seconds < 5400) return `${Math.round(seconds / 60)}m`
  if (seconds < 172800) return `${Math.round(seconds / 3600)}h`
  return `${Math.round(seconds / 86400)}d`
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="break-words text-sm font-medium">{value}</dd>
    </div>
  )
}

/** RestoreProofStrip is the one verdict atop the backups page: protection, restore proof, one action. */
export function RestoreProofStrip({
  rows,
  summary,
  onProtect,
  now,
}: {
  summary: CoverageSummary
  onProtect: () => void
  rows: CoverageRow[]
  now?: number
}) {
  const { t } = useTranslation(['backupOffServer', 'backups'])
  const [mountedAt] = useState(() => Date.now())
  const clock = now ?? mountedAt
  const posture = useBackupPosture().data
  const drills = useBackupDrills({})
  const start = useStartBackupDrill()
  const { can } = useAbilities()
  const refused = useDrillRefusedTargetIds()
  const isRefused = (r: CoverageRow) => refused.has(r.target_id ?? '')
  const drillable = rows.filter((r) => !isRefused(r))
  const refusedCount = rows.filter(
    (r) => isRefused(r) && !r.scratch && r.backup_count > 0,
  ).length
  const step = refusedCount ? <OffServerStep count={refusedCount} /> : null
  const { worst, counts } = restoreTestSummary(toApps(drillable), clock)
  const total = counts.never + counts.failed + counts.stale + counts.fresh
  const weak = total - counts.fresh
  const row =
    worst && drillable.find((r) => !r.scratch && rowLabel(r) === worst.app)
  const backupId = weak > 0 ? row?.last_backup_id : undefined
  const canTest = Boolean(backupId) && can('write')
  const running =
    start.isPending ||
    (drills.data ?? []).some(
      (d) => d.status === 'running' && d.backup_id === backupId,
    )

  function run() {
    if (!backupId) return
    start.mutate(backupId, {
      onSuccess: () => {
        toast.add({
          title: t('backups:health.drillStarted'),
          description: t('backups:health.drillStartedDescription'),
          type: 'success',
        })
      },
      onError: (err) => {
        toast.add({
          title: t('backups:health.drillFailedToast'),
          description: err.message,
          type: 'error',
        })
      },
    })
  }

  const when = row?.last_drill_at ? formatRelativeTime(row.last_drill_at) : ''
  const chip =
    worst?.state === 'never'
      ? t('restoreProof.never')
      : worst?.state === 'failed'
        ? t('restoreProof.failed', { when })
        : t('restoreProof.tested', { when })
  const headline = coverageHeadline(summary)
  const overTarget = posture?.summary.over_target ?? 0

  return (
    <>
      <section
        aria-labelledby="backup-verdict-title"
        className="space-y-3 rounded-lg border border-border bg-card p-4 shadow-floating"
      >
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0 space-y-1">
            <Display as="h2" size="section" id="backup-verdict-title">
              {t('backups:summary.protected', {
                protected: summary.protected,
                total: summary.total,
              })}
            </Display>
            <p className="text-sm text-muted-foreground">
              {t(`backups:summary.headline.${headline}`, {
                count: summary.unprotected,
                failing: summary.failing,
              })}
            </p>
          </div>
          {canTest ? (
            <Button type="button" disabled={running} onClick={run}>
              {t('restoreProof.run')}
            </Button>
          ) : summary.unprotected > 0 ? (
            <Button type="button" onClick={onProtect}>
              <ShieldCheckGlassIcon size="1.4em" aria-hidden="true" />
              {t('backups:summary.protectEverything')}
            </Button>
          ) : null}
        </div>
        <dl className="flex flex-wrap gap-x-8 gap-y-2">
          <Stat
            label={t('backups:summary.lastVerified')}
            value={
              summary.last_verified_restore
                ? formatDate(summary.last_verified_restore, '-')
                : t('backups:health.never')
            }
          />
          <Stat
            label={t('backups:summary.nextRun')}
            value={
              summary.next_run
                ? formatDate(summary.next_run, '-')
                : t('backups:health.notScheduled')
            }
          />
        </dl>
        {worst && weak > 0 ? (
          <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm">
            <span className="text-muted-foreground">
              {t('restoreProof.headline', { count: weak, total })}
            </span>
            <TruncatedText
              as="span"
              text={worst.app}
              className="truncate font-medium"
            />
            <Badge
              variant={worst.state === 'failed' ? 'destructive' : 'warning'}
            >
              {chip}
            </Badge>
            <a
              href="#coverage-list"
              className="text-muted-foreground underline-offset-4 hover:underline max-sm:inline-flex max-sm:h-8 max-sm:items-center"
            >
              {t('restoreProof.seeAll')}
            </a>
            {running ? (
              <span className="text-xs text-muted-foreground" role="status">
                {t('restoreProof.running')}
              </span>
            ) : null}
          </div>
        ) : worst ? (
          <p className="text-sm text-muted-foreground">
            {t('restoreProof.allFresh')}
          </p>
        ) : null}
        {overTarget > 0 ? (
          <p className="text-sm text-tone-danger">
            {t('backups:posture.overTarget', { count: overTarget })}
          </p>
        ) : null}
        <details className="text-sm">
          <summary className="cursor-pointer text-muted-foreground">
            {t('restoreProof.more')}
          </summary>
          <dl className="mt-2 flex flex-wrap gap-x-8 gap-y-2">
            {posture ? (
              <>
                <Stat
                  label={t('backups:posture.rpo')}
                  value={
                    span(posture.summary.worst_rpo_seconds) ??
                    t('backups:posture.notMeasured')
                  }
                />
                <Stat
                  label={t('backups:posture.rto')}
                  value={
                    span(posture.summary.worst_rto_seconds) ??
                    t('backups:posture.notMeasured')
                  }
                />
              </>
            ) : null}
            <Stat
              label={t('backups:summary.singleCopy')}
              value={String(summary.single_copy ?? 0)}
            />
            <Stat
              label={t('backups:summary.storage')}
              value={formatSize(summary.storage_bytes)}
            />
          </dl>
          {posture?.target_rpo_hours === 0 &&
          posture.target_rto_minutes === 0 ? (
            <p className="mt-2 text-xs text-muted-foreground">
              {t('backups:posture.targetsHint')}
            </p>
          ) : null}
        </details>
      </section>
      {step}
    </>
  )
}

// ref: f7039b29a0d6
