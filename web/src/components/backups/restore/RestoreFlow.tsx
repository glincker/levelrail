import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import type { CoverageRow } from '../../../types/backupCoverage'
import { rowLabel } from '../coverageHelpers'
import { ResourceLogo } from '../today/ResourceLogo'
import { RestoreGoal } from './RestoreGoal'
import { goalsFor, groupByDay, type RestoreGoalId } from './restoreModel'
import { RestoreReview } from './RestoreReview'
import { RestoreWhat, RestoreWhen } from './RestoreSource'
import { useRowHistory } from './useRowHistory'

function RestoreSteps({ row }: { row: CoverageRow }) {
  const { t } = useTranslation('backupsToday')
  const history = useRowHistory(row)
  const [backupId, setBackupId] = useState('')
  const [goal, setGoal] = useState<RestoreGoalId>('copy')

  if (history.isError) {
    return (
      <LoadError error={history.error} onRetry={() => void history.refetch()} />
    )
  }
  if (!history.data) return <Skeleton className="h-40 w-full" />
  const groups = groupByDay(history.data)
  const all = groups.flatMap((g) => g.backups)
  const selected = all.find((b) => b.id === backupId) ?? all[0]
  if (!selected) return <p className="text-sm">{t('restore.nothing')}</p>
  return (
    <div className="space-y-4">
      <RestoreWhen groups={groups} selected={selected} onSelect={setBackupId} />
      <RestoreGoal goals={goalsFor(row)} selected={goal} onSelect={setGoal} />
      <RestoreReview row={row} backup={selected} goal={goal} />
    </div>
  )
}

/** RestoreFlow is the one place a restore starts: what, when, then the goal. */
export default function RestoreFlow({
  rows,
  initial,
  onClose,
}: {
  rows: CoverageRow[]
  initial?: CoverageRow
  onClose: () => void
}) {
  const { t } = useTranslation('backupsToday')
  const [row, setRow] = useState(initial)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('restore.title')}
      subtitle={row ? undefined : t('restore.what')}
    >
      {row ? (
        <div className="space-y-4">
          <div className="flex items-center gap-2">
            <ResourceLogo row={row} />
            <span className="min-w-0 flex-1 break-all font-medium">
              {rowLabel(row)}
            </span>
            {initial ? null : (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                onClick={() => {
                  setRow(undefined)
                }}
              >
                {t('restore.change')}
              </Button>
            )}
          </div>
          <RestoreSteps
            key={`${row.kind}:${row.app_name ?? ''}:${row.name}`}
            row={row}
          />
        </div>
      ) : (
        <RestoreWhat rows={rows} onPick={setRow} />
      )}
    </ModalShell>
  )
}

// ref: cc2134fb75e5
