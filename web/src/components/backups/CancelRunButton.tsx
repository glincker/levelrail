import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useCancelRun, type CancelRunKind } from '../../queries/cancelRun'

/** Stops a running backup, restore or drill. Render it only while the run's row says running. */
export function CancelRunButton({
  kind,
  id,
}: {
  kind: CancelRunKind
  id: string
}) {
  const { t } = useTranslation('backups')
  const [open, setOpen] = useState(false)
  const cancel = useCancelRun(kind, id)
  const label = t(`cancelRun.${kind}.action`)

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={cancel.isSuccess}
        onClick={() => {
          cancel.reset()
          setOpen(true)
        }}
      >
        {cancel.isSuccess ? t('cancelRun.canceling') : label}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t(`cancelRun.${kind}.title`)}
        description={t(`cancelRun.${kind}.body`)}
        confirmLabel={label}
        pendingLabel={t('cancelRun.canceling')}
        cancelLabel={t('cancelRun.keep')}
        pending={cancel.isPending}
        error={cancel.error?.message ?? null}
        focusCancel
        onConfirm={() => {
          cancel.mutate(undefined, {
            onSuccess: () => {
              setOpen(false)
            },
          })
        }}
      />
    </>
  )
}

// ref: 64812294e964
