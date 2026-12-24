import { useTranslation } from 'react-i18next'
import { ModalShell } from '@/components/ui/modal-shell'
import { DomainDnsCheck } from './DomainDnsCheck'

export function DomainDnsRecordDialog({
  appName,
  domain,
  onClose,
}: {
  appName: string
  domain: string
  onClose: () => void
}) {
  const { t } = useTranslation('domains')
  return (
    <ModalShell
      open={true}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('page.dnsDialog.title', { domain })}
      focusBody
    >
      <div className="grid gap-4">
        <DomainDnsCheck appName={appName} domain={domain} />
      </div>
    </ModalShell>
  )
}
