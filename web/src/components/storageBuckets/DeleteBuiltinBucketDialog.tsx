import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useDeleteStorageBucket } from '../../queries/storageBuckets'
import type { StorageBucket } from '../../types/storageBuckets'

/** DeleteBuiltinBucketDialog deletes a bucket and offers a purge only after a refusal. */
export function DeleteBuiltinBucketDialog({
  bucket,
  onClose,
}: Readonly<{ bucket: StorageBucket; onClose: () => void }>) {
  const { t } = useTranslation('storageBuckets')
  const remove = useDeleteStorageBucket()
  const [purge, setPurge] = useState(false)
  const refused = remove.error?.status === 409
  let error: string | null = null
  if (refused) {
    error = remove.error?.message.includes('not empty')
      ? t('builtin.notEmpty')
      : t('builtin.cannotCheck')
  } else if (remove.error) {
    error = `${t('builtin.deleteFailed')} ${remove.error.message}`
  }

  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      title={t('builtin.deleteTitle', { name: bucket.name })}
      description={t('builtin.deleteDescription')}
      confirmLabel={t('builtin.delete')}
      tone="destructive"
      requireTyped={purge ? bucket.name : undefined}
      pending={remove.isPending}
      error={error}
      onConfirm={() => {
        remove.mutate(
          { id: bucket.id, purge },
          {
            onSuccess: () => {
              toast.add({ title: t('builtin.deleted'), type: 'success' })
              onClose()
            },
          },
        )
      }}
    >
      {refused || purge ? (
        <div className="flex items-center gap-3">
          <Switch
            id={`purge-${bucket.id}`}
            checked={purge}
            onCheckedChange={setPurge}
          />
          <Label htmlFor={`purge-${bucket.id}`}>{t('builtin.purge')}</Label>
        </div>
      ) : null}
    </ConfirmDialog>
  )
}

// ref: 052b2163c27f
