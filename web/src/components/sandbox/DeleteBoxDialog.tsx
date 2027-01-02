import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatDateTime } from '@/lib/formatDate'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import type { InstaboxBox } from '../../queries/instabox'

export function DeleteBoxDialog({
  box,
  pending,
  error,
  onClose,
  onConfirm,
}: {
  box: InstaboxBox | null
  pending: boolean
  error: string | undefined
  onClose: () => void
  onConfirm: (id: string) => void
}) {
  const t = useUntypedNamespaceT('instabox')
  return (
    <ConfirmDialog
      open={box !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      tone="destructive"
      title={t('delete.title')}
      consequences={
        box
          ? [
              t('delete.box', { name: box.name, state: box.state }),
              t('delete.expiry', { when: formatDateTime(box.delete_at) }),
              t('delete.lost'),
              ...(box.managed ? [] : [t('delete.unmanaged')]),
            ]
          : []
      }
      confirmLabel={t('delete.confirm')}
      pending={pending}
      error={error}
      onConfirm={() => {
        if (box) onConfirm(box.id)
      }}
    />
  )
}

// ref: d363b907f43c
