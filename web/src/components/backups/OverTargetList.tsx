import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import type {
  BackupPostureResource,
  CoverageRow,
} from '../../types/backupCoverage'
import { DatabaseBackupNow, VolumeBackupNow } from './CoverageRowActions'
import { span } from './postureSpan'

/** OverTargetList turns the over-target count into the rows behind it, each with Back up now. */
export function OverTargetList({
  count,
  resources,
  rows,
}: {
  count: number
  resources: BackupPostureResource[]
  rows: CoverageRow[]
}) {
  const { t } = useTranslation('backups')
  const [open, setOpen] = useState(false)
  const over = resources.filter((r) => r.rpo_over_target || r.rto_over_target)
  const summary = t('posture.overTarget', { count })

  if (over.length === 0) {
    return <p className="text-sm text-tone-danger">{summary}</p>
  }

  return (
    <div className="space-y-2">
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="-ml-2 text-tone-danger"
        aria-expanded={open}
        onClick={() => {
          setOpen((v) => !v)
        }}
      >
        {summary}
      </Button>
      {open ? (
        <ul className="divide-y divide-border rounded-md border border-border">
          {over.map((r) => {
            const row = rows.find(
              (x) =>
                x.kind === r.kind &&
                x.name === r.name &&
                (x.app_name ?? '') === (r.app_name ?? ''),
            )
            const label = r.app_name ? `${r.app_name} / ${r.name}` : r.name
            return (
              <li
                key={`${r.kind}:${label}`}
                className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-sm"
              >
                <div className="min-w-0">
                  <p className="break-words font-medium">{label}</p>
                  <p className="text-xs text-muted-foreground">
                    {r.rpo_over_target
                      ? t('posture.rowRpo', {
                          age: span(r.rpo_seconds) ?? '-',
                          target: span(r.target_rpo_seconds) ?? '-',
                        })
                      : null}
                    {r.rpo_over_target && r.rto_over_target ? ' · ' : null}
                    {r.rto_over_target
                      ? t('posture.rowRto', {
                          time: span(r.rto_seconds) ?? '-',
                          target: span(r.target_rto_seconds) ?? '-',
                        })
                      : null}
                  </p>
                </div>
                {row ? (
                  row.kind === 'volume' ? (
                    <VolumeBackupNow row={row} />
                  ) : (
                    <DatabaseBackupNow row={row} />
                  )
                ) : null}
              </li>
            )
          })}
        </ul>
      ) : null}
    </div>
  )
}

// ref: 07b33cdb6ef7
