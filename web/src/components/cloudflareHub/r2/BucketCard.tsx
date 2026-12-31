import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  ArchiveGlassIcon,
  DatabaseGlassIcon,
  GlobeGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon } from '@/components/BrandIcon'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { formatSize } from '@/lib/format'
import type { R2Bucket } from '../../../queries/cloudflareR2'
import { usagePercent } from './r2Model'

function UsageBar({
  label,
  value,
  text,
  percent,
}: Readonly<{
  label: string
  value: number | null
  text: string
  percent: number
}>) {
  return (
    <div className="grid min-w-32 flex-1 gap-0.5 text-xs">
      <span className="flex justify-between gap-2 text-muted-foreground">
        <span>{label}</span>
        <span className="text-foreground">{text}</span>
      </span>
      <svg
        role="img"
        aria-label={`${label} ${text}`}
        className="h-1.5 w-full overflow-hidden rounded-full"
        preserveAspectRatio="none"
        viewBox="0 0 100 1"
      >
        <rect width={100} height={1} className="fill-muted" />
        {value === null ? null : (
          <rect width={percent} height={1} className="fill-tone-info-solid" />
        )}
      </svg>
    </div>
  )
}

export function BucketCard({
  bucket,
  maxBytes,
  maxObjects,
  canWrite,
  canBackup,
  writeReason,
  onPublic,
  onBackup,
  onStorage,
  onDelete,
}: Readonly<{
  bucket: R2Bucket
  maxBytes: number
  maxObjects: number
  canWrite: boolean
  canBackup: boolean
  writeReason: string
  onPublic: () => void
  onBackup: () => void
  onStorage: () => void
  onDelete: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const { public: pub } = bucket
  const isPublic = pub.r2_dev || pub.domains.some((d) => d.enabled)
  const reported = bucket.bytes !== null || bucket.objects !== null
  return (
    <li className="grid gap-2 rounded-xl bg-muted/40 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <BrandIcon name="cloudflare" className="size-4 shrink-0" />
        <h3 className="min-w-0 font-mono text-sm font-medium break-all">
          {bucket.name}
        </h3>
        <Badge variant="muted">
          {t(`r2.location.${bucket.location}`, bucket.location)}
        </Badge>
        <Badge variant="muted">
          {t(`r2.class.${bucket.storage_class}`, bucket.storage_class)}
        </Badge>
        <Badge variant={isPublic ? 'warning' : 'muted'}>
          {isPublic ? t('r2.public') : t('r2.private')}
        </Badge>
        <div className="ml-auto flex flex-wrap items-center gap-1">
          {canWrite ? null : (
            <span className="text-xs text-muted-foreground">{writeReason}</span>
          )}
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={!canWrite}
            onClick={onPublic}
          >
            <GlobeGlassIcon />
            {t('r2.accessBtn')}
          </Button>
          {canBackup ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={!canWrite}
              onClick={onStorage}
            >
              <ArchiveGlassIcon />
              {t('r2.storageBtn')}
            </Button>
          ) : null}
          {canBackup ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={!canWrite}
              onClick={onBackup}
            >
              <DatabaseGlassIcon />
              {t('r2.backupBtn')}
            </Button>
          ) : null}
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={!canWrite}
            aria-label={t('r2.deleteAria', { name: bucket.name })}
            onClick={onDelete}
          >
            <TrashGlassIcon />
          </Button>
        </div>
      </div>
      {reported ? (
        <div className="flex flex-wrap gap-3">
          <UsageBar
            label={t('r2.size')}
            value={bucket.bytes}
            text={
              bucket.bytes === null
                ? t('r2.notReported')
                : formatSize(bucket.bytes)
            }
            percent={usagePercent(bucket.bytes, maxBytes)}
          />
          <UsageBar
            label={t('r2.objects')}
            value={bucket.objects}
            text={
              bucket.objects === null
                ? t('r2.notReported')
                : t('r2.objectCount', { count: bucket.objects })
            }
            percent={usagePercent(bucket.objects, maxObjects)}
          />
        </div>
      ) : (
        <p className="text-xs text-muted-foreground">
          {t('r2.usageNotReported')}
        </p>
      )}
      {pub.r2_dev || pub.domains.length > 0 ? (
        <ul className="flex flex-wrap gap-1.5" aria-label={t('r2.publicUrls')}>
          {pub.r2_dev ? (
            <li>
              <Badge variant="warning">{t('r2.r2dev')}</Badge>
            </li>
          ) : null}
          {pub.domains.map((d) => (
            <li key={d.domain}>
              <Badge variant={d.enabled ? 'warning' : 'muted'}>
                {d.domain}
              </Badge>
            </li>
          ))}
        </ul>
      ) : null}
      {bucket.backup_targets.length > 0 ? (
        <ul
          className="flex flex-wrap items-center gap-1.5"
          aria-label={t('r2.targets')}
        >
          {bucket.backup_targets.map((b) => (
            <li key={b.id}>
              <Link
                to="/backups"
                className="rounded-md focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
              >
                <Badge variant="info">{b.name}</Badge>
              </Link>
            </li>
          ))}
        </ul>
      ) : null}
    </li>
  )
}

// ref: e147dcd3eb96
