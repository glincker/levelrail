import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Display } from '@/components/ui/typography'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { formatDate, formatSize } from '../../lib/format'
import { useBackupDrills } from '../../queries/backupProtection'
import { useBackupPosture } from '../../queries/backupCoverage'
import { useStartBackupDrills } from '../../queries/restoreDrillBatch'
import type { CoverageRow, CoverageSummary } from '../../types/backupCoverage'
import { coverageHeadline } from './coverageHelpers'
import { useDrillRefusedTargetIds } from './drillRefusal'
import { OffServerStep } from './OffServerStep'
import { OverTargetList } from './OverTargetList'
import { proofTiles } from './proofTiles'
import { span } from './postureSpan'
import { RestoreProofBoard } from './RestoreProofBoard'
import { TestEveryRestore } from './TestEveryRestore'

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
  const start = useStartBackupDrills()
  const { can } = useAbilities()
  const refused = useDrillRefusedTargetIds()
  const tiles = proofTiles(rows, refused, clock)
  const refusedCount = tiles.filter((x) => x.state === 'off_server').length
  const step = refusedCount ? <OffServerStep count={refusedCount} /> : null
  const tested = tiles.filter(
    (x) => x.state !== 'off_server' && x.state !== 'no_backup',
  )
  const total = tested.length
  const unproven = tested.filter((x) => x.state !== 'fresh')
  const weak = unproven.length
  const ids = unproven.flatMap((x) => (x.backupId ? [x.backupId] : []))
  const active = new Set(
    (drills.data ?? [])
      .filter((d) => d.status === 'running')
      .map((d) => d.backup_id),
  )
  const idle = ids.filter((id) => !active.has(id))
  const canTest = ids.length > 0 && can('write:sensitive')
  const running = start.isPending || idle.length < ids.length

  function run() {
    start.mutate(idle, {
      onSuccess: (result) => {
        if (result.error === undefined) {
          toast.add({
            title: t('backups:health.drillStarted'),
            description: t('backups:health.drillStartedDescription'),
            type: 'success',
          })
          return
        }
        toast.add({
          title: t('backups:health.drillFailedToast'),
          description:
            result.total > 1
              ? `${t('restoreProof.partial', { started: result.started, total: result.total })} ${result.error}`
              : result.error,
          type: 'error',
        })
      },
    })
  }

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
            <Button
              type="button"
              disabled={start.isPending || idle.length === 0}
              onClick={run}
            >
              {ids.length > 1
                ? t('restoreProof.runMany', { count: ids.length })
                : t('restoreProof.run')}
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
        <RestoreProofBoard tiles={tiles} />
        <TestEveryRestore tiles={tiles} />
        {weak > 0 ? (
          <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm">
            <span className="text-muted-foreground">
              {t('restoreProof.headline', { count: weak, total })}
            </span>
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
        ) : total > 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('restoreProof.allFresh')}
          </p>
        ) : null}
        {overTarget > 0 ? (
          <OverTargetList
            count={overTarget}
            resources={posture?.resources ?? []}
            rows={rows}
          />
        ) : null}
        <dl className="flex flex-wrap gap-x-8 gap-y-2">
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
        {posture?.target_rpo_hours === 0 && posture.target_rto_minutes === 0 ? (
          <p className="mt-2 text-xs text-muted-foreground">
            {t('backups:posture.targetsHint')}
          </p>
        ) : null}
      </section>
      {step}
    </>
  )
}

// ref: f7039b29a0d6
