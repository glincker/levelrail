import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { formatBytes, formatDate } from '../../../lib/format'
import type { CoverageRow, CoverageTarget } from '../../../types/backupCoverage'
import { rowLabel } from '../coverageHelpers'
import { CoverageRowActions } from '../CoverageRowActions'
import { DayStrip } from './DayStrip'
import { RecentRuns } from './RecentRuns'
import { ResourceLogo } from './ResourceLogo'
import { STATUS_VARIANT } from './statusLook'
import { resourceStatus } from './todayModel'

function Fact({ label, value }: { label: string; value: string }) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd>{value}</dd>
    </>
  )
}

/** ResourcePanel shows everything known about one resource beside the list. */
export default function ResourcePanel({
  row,
  targets,
  onNeedTarget,
  onClose,
}: {
  row: CoverageRow
  targets: CoverageTarget[]
  onNeedTarget: () => void
  onClose: () => void
}) {
  const { t } = useTranslation(['backupsToday', 'backups'])
  const status = resourceStatus(row)
  const name = (id: string) =>
    targets.find((x) => x.id === id)?.name ?? t('backups:coverage.unknownPlace')
  const when = (iso: string | undefined, fallback: string) =>
    iso ? formatDate(iso, '-') : fallback
  return (
    <Sheet
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <SheetContent side="right" sizeKey="backup-resource">
        <SheetHeader>
          <SheetTitle className="flex items-center gap-2">
            <ResourceLogo row={row} />
            {rowLabel(row)}
          </SheetTitle>
          <SheetDescription>{t(`proof.${status}`)}</SheetDescription>
        </SheetHeader>
        <div className="space-y-4 overflow-y-auto px-4 pb-4">
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant={STATUS_VARIANT[status]}>
              {t(`status.${status}`)}
            </Badge>
            {row.encrypted ? (
              <Badge variant="outline">{t('panel.encrypted')}</Badge>
            ) : null}
          </div>
          {row.reason ? <p>{row.reason}</p> : null}
          {row.days?.length ? <DayStrip days={row.days} /> : null}
          <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
            <Fact
              label={t('backups:coverage.lastBackup')}
              value={when(row.last_backup_at, t('backups:health.none'))}
            />
            <Fact
              label={t('backups:coverage.lastRestore')}
              value={when(row.last_verified_at, t('backups:health.never'))}
            />
            <Fact
              label={t('backups:coverage.nextRun')}
              value={when(row.next_run, t('backups:health.notScheduled'))}
            />
            <Fact
              label={t('backups:coverage.size')}
              value={formatBytes(row.total_bytes)}
            />
            <Fact label={t('panel.backups')} value={String(row.backup_count)} />
          </dl>
          {row.places?.length ? (
            <ul aria-label={t('panel.places')} className="space-y-1">
              {row.places.map((place) => (
                <li
                  key={`${place.role}:${place.target_id}`}
                  className="flex items-center gap-2"
                >
                  <span>{name(place.target_id)}</span>
                  {place.status === 'succeeded' ? null : (
                    <Badge variant="muted">
                      {t(`backups:coverage.copyStatus.${place.status}`, {
                        name: name(place.target_id),
                      })}
                    </Badge>
                  )}
                </li>
              ))}
            </ul>
          ) : null}
          <RecentRuns row={row} />
          <CoverageRowActions
            row={row}
            targets={targets}
            onNeedTarget={onNeedTarget}
          />
          <Link
            to={
              row.kind === 'volume'
                ? '/apps/$name/volumes'
                : '/databases/$name/overview'
            }
            params={{
              name: row.kind === 'volume' ? (row.app_name ?? '') : row.name,
            }}
            className="underline underline-offset-2"
          >
            {t('panel.openPage')}
          </Link>
        </div>
      </SheetContent>
    </Sheet>
  )
}

// ref: aa4427f2ef00
