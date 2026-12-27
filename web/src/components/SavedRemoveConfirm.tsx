import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'

export interface SavedItem {
  id: string
  name: string
}

/** One confirm for deleting a saved search, query or view. */
export function SavedRemoveConfirm({
  item,
  pending,
  error,
  onCancel,
  onConfirm,
}: {
  item: SavedItem | null
  pending: boolean
  error?: string | null
  onCancel: () => void
  onConfirm: (id: string) => void
}) {
  const { t } = useTranslation('resources')
  return (
    <ConfirmDialog
      open={item !== null}
      onOpenChange={(open) => {
        if (!open) onCancel()
      }}
      title={t('savedRemove.title', { name: item?.name ?? '' })}
      description={t('savedRemove.description')}
      confirmLabel={t('savedRemove.confirm')}
      tone="destructive"
      pending={pending}
      error={error}
      onConfirm={() => {
        if (item) onConfirm(item.id)
      }}
    />
  )
}

// ref: 05dffdf90bd1
