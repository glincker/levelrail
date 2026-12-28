import { useTranslation } from 'react-i18next'
import { ModalShell } from '@/components/ui/modal-shell'
import { ExecTab } from './apps/tabs/ExecTab'

// The member app's own exec tab, so access rules and audit are the same as there.
export function ComposeServiceShell({
  member,
  service,
  onClose,
}: {
  member: string | null
  service: string
  onClose: () => void
}) {
  const { t } = useTranslation('compose')
  return (
    <ModalShell
      open={member !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      keepOpenOnOutsidePress
      size="xl"
      title={t('shell.title', { service })}
      subtitle={member}
    >
      {member ? <ExecTab name={member} /> : null}
    </ModalShell>
  )
}

// ref: d2f2a480c570
