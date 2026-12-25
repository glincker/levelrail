import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { GuestLinkPanel } from './apps/GuestLinkCard'

export default function PreviewShareDialog({
  appName,
  prNumber,
  onClose,
}: {
  appName: string
  prNumber: number
  onClose: () => void
}) {
  const { t } = useTranslation('previews')
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('share.title', { number: prNumber })}
      subtitle={t('share.description')}
      focusBody
    >
      <GuestLinkPanel appName={appName} prNumber={prNumber} />
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('share.done')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}
