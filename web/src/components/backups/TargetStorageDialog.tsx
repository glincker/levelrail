import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Input } from '@/components/ui/input'
import { monthlyStorageCost } from '../../lib/storageCost'
import { useUsageSettings } from '../../queries/usage'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { formatDateTime } from '@/lib/formatDate'
import { formatSize } from '@/lib/format'
import { labelOf } from '@/lib/labelOf'
import {
  useStartStorageCheck,
  useStorageCheck,
  type StorageUsage,
} from '../../queries/backupTargetStorage'
import type { BackupTarget } from '../../types/backupTarget'
import { LeftBehindList } from './LeftBehindList'
import { MissingBackupsList } from './MissingBackupsList'
import { RetentionPlanSection } from './RetentionPlanSection'

const BAR_FILLS = [
  'fill-primary',
  'fill-tone-warning-solid',
  'fill-muted-foreground',
  'fill-primary/60',
  'fill-primary/30',
]

// SVG widths are attributes, so the split needs no inline style.
function UsageBar({
  usage,
  total,
  label,
}: {
  usage: StorageUsage[]
  total: number
  label: string
}) {
  const share = (bytes: number) => (total > 0 ? (bytes / total) * 100 : 0)
  const offsets = usage.map((_, i) =>
    usage.slice(0, i).reduce((sum, u) => sum + share(u.bytes), 0),
  )
  return (
    <svg
      role="img"
      aria-label={label}
      viewBox="0 0 100 4"
      preserveAspectRatio="none"
      className="h-3 w-full rounded-full bg-muted"
    >
      {usage.map((u, i) => (
        <rect
          key={`${u.kind}/${u.resource}`}
          x={offsets[i]}
          y={0}
          width={share(u.bytes)}
          height={4}
          className={BAR_FILLS[i % BAR_FILLS.length]}
        />
      ))}
    </svg>
  )
}

export function TargetStorageDialog({
  target,
  onClose,
}: {
  target: BackupTarget
  onClose: () => void
}) {
  const { t } = useTranslation('backupStorage')
  const check = useStorageCheck(target.id)
  const start = useStartStorageCheck(target.id)
  const data = check.data
  const report = data?.report
  const running = data?.state === 'running' || start.isPending
  const usage = report?.usage ?? []
  const missing = report?.missing ?? []
  const items = report?.items ?? []
  const kinds: Record<string, string> = {
    database_dump: t('kind.database_dump'),
    volume: t('kind.volume'),
    compose_database: t('kind.compose_database'),
    base_backup: t('kind.base_backup'),
    point_in_time_logs: t('kind.point_in_time_logs'),
    control_plane: t('kind.control_plane'),
    log_archive: t('kind.log_archive'),
    mail: t('kind.mail'),
    app_bucket: t('kind.app_bucket'),
    build_cache: t('kind.build_cache'),
    incremental_repository: t('kind.incremental_repository'),
    test_objects: t('kind.test_objects'),
    copy_manifest: t('kind.copy_manifest'),
    other: t('kind.other'),
  }
  const error = start.error ?? check.error
  const prices = useUsageSettings().data?.settings
  const [priceText, setPriceText] = useState<string | null>(null)
  const price = priceText ?? String(prices?.storage_gib_month || '')
  const cost = monthlyStorageCost(report?.bytes ?? 0, Number(price))

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('title', { name: target.name })}
    >
      <div className="space-y-4">
        <div className="flex flex-wrap items-center gap-3">
          <Button
            type="button"
            size="sm"
            disabled={running}
            onClick={() => start.mutate()}
          >
            {running ? t('checking') : t('check')}
          </Button>
          {report ? (
            <span className="text-sm text-muted-foreground">
              {t('summary', {
                count: report.objects,
                size: formatSize(report.bytes),
                at: formatDateTime(new Date(report.checked_at)),
              })}
            </span>
          ) : null}
        </div>
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error.message}
          </p>
        ) : null}
        {data?.state === 'failed' ? (
          <p className="text-sm text-destructive">{data.error}</p>
        ) : null}
        {report ? (
          <>
            {report.partial ? (
              <p className="text-sm text-tone-warning">{t('partial')}</p>
            ) : null}
            {!report.missing_checked ? (
              <p className="text-sm text-tone-warning">
                {t('missing.notChecked')}
              </p>
            ) : null}
            {missing.length > 0 ? (
              <MissingBackupsList
                missing={missing}
                truncated={report.missing_truncated}
              />
            ) : null}
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <label htmlFor="storage-price">{t('cost.price')}</label>
              <Input
                id="storage-price"
                type="number"
                min="0"
                step="0.001"
                className="w-28"
                value={price}
                onChange={(e) => {
                  setPriceText(e.target.value)
                }}
              />
              <span className="text-muted-foreground">
                {cost === null
                  ? t('cost.noPrice')
                  : t('cost.monthly', {
                      amount:
                        `${cost.toFixed(2)} ${prices?.currency ?? ''}`.trim(),
                    })}
              </span>
            </div>
            <UsageBar
              usage={usage}
              total={report.bytes}
              label={t('barLabel')}
            />
            <ul className="max-h-48 overflow-y-auto text-sm">
              {usage.map((u) => (
                <li
                  key={`${u.kind}/${u.resource}`}
                  className="flex justify-between gap-3"
                >
                  <TruncatedText
                    text={
                      u.resource
                        ? `${labelOf(kinds, u.kind)}: ${u.resource}`
                        : labelOf(kinds, u.kind)
                    }
                  />
                  <span className="shrink-0 text-muted-foreground">
                    {formatSize(u.bytes)}
                  </span>
                </li>
              ))}
            </ul>
            {report.old_versions > 0 ? (
              <p className="text-sm text-tone-warning">
                {t('oldVersions', {
                  count: report.old_versions,
                  size: formatSize(report.old_version_bytes),
                })}
              </p>
            ) : null}
            {report.object_lock ? (
              <p className="text-sm text-tone-warning">{t('objectLock')}</p>
            ) : null}
            {(report.unsupported ?? []).length > 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('unsupported')}
              </p>
            ) : null}
            {items.length > 0 || missing.length === 0 ? (
              <section className="space-y-2">
                <h3 className="text-sm font-medium">{t('leftBehind')}</h3>
                <LeftBehindList
                  key={report.checked_at}
                  targetId={target.id}
                  targetName={target.name}
                  versioning={report.versioning}
                  items={items}
                />
                {report.items_truncated ? (
                  <p className="text-sm text-muted-foreground">
                    {t('truncated')}
                  </p>
                ) : null}
              </section>
            ) : null}
          </>
        ) : null}
        <RetentionPlanSection targetId={target.id} />
      </div>
    </ModalShell>
  )
}

// ref: e4f032dcf73a
