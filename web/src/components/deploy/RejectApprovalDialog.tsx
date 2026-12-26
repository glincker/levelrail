import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'

// Rejecting is final, so it takes a confirm step with an optional reason.
export function RejectApprovalDialog({
  appName,
  busy,
  onClose,
  onConfirm,
}: Readonly<{
  appName: string
  busy: boolean
  onClose: () => void
  onConfirm: (reason?: string) => void
}>) {
  const { t } = useTranslation('riskyApprovals')
  const [reason, setReason] = useState('')
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      focusBody
      keepOpenOnOutsidePress
      title={t('queue.dialog.title', { app: appName })}
      subtitle={t('queue.dialog.description')}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('queue.dialog.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={busy}
            onClick={() => onConfirm(reason.trim() || undefined)}
          >
            {busy ? t('queue.dialog.busy') : t('queue.dialog.confirm')}
          </Button>
        </>
      }
    >
      <div className="space-y-1.5">
        <Label htmlFor="reject-reason">{t('queue.dialog.reasonLabel')}</Label>
        <Textarea
          id="reject-reason"
          value={reason}
          onChange={(e) => setReason(e.target.value)}
          placeholder={t('queue.dialog.reasonPlaceholder')}
        />
      </div>
    </ModalShell>
  )
}

// ref: e8d544489fbe
