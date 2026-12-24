import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'

export function RestartServerDialog({
  open,
  onOpenChange,
  pending,
  error,
  onConfirm,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  pending: boolean
  error?: string
  onConfirm: () => void
}) {
  const { t } = useTranslation('updates')
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      size="sm"
      title={t('control.restartTitle')}
      subtitle={t('control.restartBody')}
      focusBody
    >
      <div className="grid gap-4">
        {error ? (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => onOpenChange(false)}
          >
            {t('schedule.cancel')}
          </Button>
          <Button type="button" disabled={pending} onClick={onConfirm}>
            {pending ? t('control.restarting') : t('control.restartConfirm')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
