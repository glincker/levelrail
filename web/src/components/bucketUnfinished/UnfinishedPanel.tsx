import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { formatDateTime } from '@/lib/formatDate'
import { formatSize } from '@/lib/format'
import {
  useBucketUnfinished,
  useRemoveBucketUnfinished,
  type UnfinishedUpload,
} from '../../queries/bucketUnfinished'

export function UnfinishedPanel({ bucketId }: Readonly<{ bucketId: string }>) {
  const { t } = useTranslation('bucketUnfinished')
  const { data, error, isPending } = useBucketUnfinished(bucketId)
  const remove = useRemoveBucketUnfinished(bucketId)
  // The confirmed list is frozen, so only what was shown is removed.
  const [confirming, setConfirming] = useState<UnfinishedUpload[] | null>(null)

  if (isPending) return <p className="text-sm">{t('checking')}</p>
  if (error) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {t('failed', { error: error.message })}
      </p>
    )
  }
  if (!data.supported) return <p className="text-sm">{t('unsupported')}</p>

  const old = data.uploads.filter((u) => u.old_enough)
  const oldest = data.uploads.reduce<string | null>(
    (min, u) => (min === null || u.started < min ? u.started : min),
    null,
  )
  const days = Math.round(data.min_age_seconds / 86400)
  const summaryKey = data.uploads.every((u) => u.size_known)
    ? 'summary'
    : 'summaryAtLeast'
  const kept = remove.data?.results.find((r) => r.result !== 'removed')

  return (
    <div className="space-y-2 text-sm">
      <p>
        {oldest === null
          ? t('none')
          : t(summaryKey, {
              count: data.uploads.length,
              size: formatSize(data.bytes),
              when: formatDateTime(new Date(oldest)),
            })}
      </p>
      {data.truncated ? <p>{t('truncated')}</p> : null}
      {remove.data ? (
        <p role="status">
          {t('removed', {
            removed: remove.data.removed,
            total: remove.data.results.length,
          })}{' '}
          {kept?.reason ? t(`reason.${kept.reason}`) : null}
        </p>
      ) : null}
      {old.length > 0 ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            remove.reset()
            setConfirming(old)
          }}
        >
          <TrashGlassIcon className="size-4" aria-hidden />
          {t('remove', { count: old.length, days })}
        </Button>
      ) : null}
      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(open) => (open ? undefined : setConfirming(null))}
        title={t('confirm.title', { count: confirming?.length ?? 0 })}
        description={t('confirm.lead')}
        confirmLabel={t('confirm.action')}
        tone="destructive"
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          if (!confirming) return
          remove.mutate(confirming, {
            onSuccess: () => setConfirming(null),
          })
        }}
      >
        <ul className="max-h-48 space-y-1 overflow-y-auto font-mono text-xs break-all">
          {confirming?.map((u) => (
            <li key={u.upload_id}>
              {u.key} ({u.size_known ? formatSize(u.bytes) : t('sizeUnknown')},{' '}
              {formatDateTime(new Date(u.started))})
            </li>
          ))}
        </ul>
      </ConfirmDialog>
    </div>
  )
}

// ref: 2e8a49aadf3f
