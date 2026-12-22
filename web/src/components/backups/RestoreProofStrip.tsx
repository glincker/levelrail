import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import {
  restoreTestSummary,
  type RestoreProofApp,
} from '../../lib/restoreTestSummary'
import { formatRelativeTime } from '../../lib/relativeTime'
import {
  useBackupDrills,
  useStartBackupDrill,
} from '../../queries/backupProtection'
import type { CoverageRow } from '../../types/backupCoverage'
import { rowLabel } from './coverageHelpers'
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

/** RestoreProofStrip leads the backups page with the worst restore proof and one test button. */
export function RestoreProofStrip({
  rows,
  now,
}: {
  rows: CoverageRow[]
  now?: number
}) {
  const { t } = useTranslation('backups')
  const [mountedAt] = useState(() => Date.now())
  const clock = now ?? mountedAt
  const drills = useBackupDrills({})
  const start = useStartBackupDrill()
  const { can } = useAbilities()
  const summary = useMemo(
    () => restoreTestSummary(toApps(rows), clock),
    [rows, clock],
  )
  const { worst, counts } = summary
  if (!worst) return null

  const total = counts.never + counts.failed + counts.stale + counts.fresh
  const weak = total - counts.fresh
  const row = rows.find((r) => !r.scratch && rowLabel(r) === worst.app)
  const backupId = row?.last_backup_id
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
          title: t('health.drillStarted'),
          description: t('health.drillStartedDescription'),
          type: 'success',
        })
      },
      onError: (err) => {
        toast.add({
          title: t('health.drillFailedToast'),
          description: err.message,
          type: 'error',
        })
      },
    })
  }

  if (weak === 0) {
    return (
      <section
        aria-labelledby="restore-proof-title"
        className="flex items-center gap-2 rounded-lg border border-border bg-card px-4 py-3 text-sm shadow-floating"
      >
        <ShieldCheckGlassIcon size="1.4em" aria-hidden="true" />
        <h2 id="restore-proof-title" className="font-medium">
          {t('restoreProof.title')}
        </h2>
        <p className="text-muted-foreground">{t('restoreProof.allFresh')}</p>
      </section>
    )
  }

  const when = row?.last_drill_at ? formatRelativeTime(row.last_drill_at) : ''
  const chip =
    worst.state === 'never'
      ? t('restoreProof.never')
      : worst.state === 'failed'
        ? t('restoreProof.failed', { when })
        : t('restoreProof.tested', { when })

  return (
    <section
      aria-labelledby="restore-proof-title"
      className="flex flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border border-border bg-card px-4 py-3 shadow-floating"
    >
      <ShieldCheckGlassIcon size="1.4em" aria-hidden="true" />
      <div className="min-w-0 flex-1 space-y-0.5">
        <h2 id="restore-proof-title" className="text-sm font-medium">
          {t('restoreProof.title')}
        </h2>
        <p className="text-sm text-muted-foreground">
          {t('restoreProof.headline', { count: weak, total })}
        </p>
      </div>
      <div className="flex min-w-0 items-center gap-2 text-sm">
        <TruncatedText
          as="span"
          text={worst.app}
          className="truncate font-medium"
        />
        <Badge variant={worst.state === 'failed' ? 'destructive' : 'warning'}>
          {chip}
        </Badge>
      </div>
      <div className="flex items-center gap-3">
        {backupId && can('write') ? (
          <Button
            type="button"
            size="sm"
            className="max-sm:h-8"
            disabled={running}
            onClick={run}
          >
            {t('restoreProof.run')}
          </Button>
        ) : null}
        {running ? (
          <span className="text-xs text-muted-foreground" role="status">
            {t('restoreProof.running')}
          </span>
        ) : null}
        <a
          href="#coverage-list"
          className="text-sm text-muted-foreground underline-offset-4 hover:underline max-sm:inline-flex max-sm:h-8 max-sm:items-center"
        >
          {t('restoreProof.seeAll')}
        </a>
      </div>
    </section>
  )
}

// ref: f7039b29a0d6
