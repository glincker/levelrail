import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useRemovalPlan, useRemoveKeptImage } from '../../queries/imageKeep'

export default function RemoveKeptImageDialog({
  id,
  onClose,
}: {
  id: string
  onClose: () => void
}) {
  const { t } = useTranslation('imageKeep')
  const plan = useRemovalPlan(id)
  const remove = useRemoveKeptImage()
  const data = plan.data
  const error = remove.error ?? plan.error

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('remove.title')}
    >
      <div className="space-y-2 text-sm">
        {data ? (
          <>
            <p className="font-mono text-xs break-all">{data.image.copy_ref}</p>
            <p>
              {data.blocked
                ? t('remove.blocked', {
                    apps:
                      (data.image.used_by ?? []).join(', ') ||
                      t('remove.otherApps'),
                  })
                : data.copy_remains
                  ? t('remove.forgetOnly')
                  : t('remove.deletes')}
            </p>
          </>
        ) : null}
        {error ? (
          <p role="alert" className="text-destructive">
            {error.message}
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button type="button" variant="outline" size="sm" onClick={onClose}>
          {t('close')}
        </Button>
        <Button
          type="button"
          variant="destructive"
          size="sm"
          disabled={!data || data.blocked || remove.isPending}
          onClick={() => {
            if (data) {
              remove.mutate(
                { id, planHash: data.plan_hash },
                { onSuccess: onClose },
              )
            }
          }}
        >
          {t('remove.confirm')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: fec1e59dc9ed
