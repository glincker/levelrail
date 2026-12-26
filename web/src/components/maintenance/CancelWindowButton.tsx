import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { useDeleteScheduledMaintenance } from '../../queries/scheduledMaintenance'

export function CancelWindowButton({
  id,
  title,
}: {
  id: string
  title: string
}) {
  const { t } = useTranslation('maintenance')
  const remove = useDeleteScheduledMaintenance()
  return (
    <ConfirmAction
      trigger={(open) => (
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={remove.isPending}
          onClick={open}
        >
          <TrashGlassIcon className="size-5" aria-hidden="true" />
          {t('cancel')}
        </Button>
      )}
      title={t('cancelTitle', { title })}
      consequences={[t('cancelConsequence')]}
      confirmLabel={t('cancel')}
      pending={remove.isPending}
      error={remove.error?.message ?? null}
      onOpenChange={(open) => {
        if (!open) remove.reset()
      }}
      onConfirm={(done) => {
        remove.mutate(id, { onSuccess: done })
      }}
    />
  )
}

// ref: 9336ec8a8322
