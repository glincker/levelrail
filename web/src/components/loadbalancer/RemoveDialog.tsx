import { useTranslation } from 'react-i18next'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'

export function RemoveDialog({
  appName,
  open,
  pending,
  onOpenChange,
  onConfirm,
}: {
  appName: string
  open: boolean
  pending: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
}) {
  const { t } = useTranslation('statePlaceholders')
  return (
    <ModalShell open={open} onOpenChange={onOpenChange} size="sm" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('lb.remove.title')}</DialogTitle>
          <DialogDescription>
            {t('lb.remove.description', { app: appName })}
          </DialogDescription>
        </ModalHeader>
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
          >
            {t('lb.remove.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={pending}
            onClick={onConfirm}
          >
            {t('lb.remove.confirm')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
