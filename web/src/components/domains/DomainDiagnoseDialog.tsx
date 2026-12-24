import { Suspense, lazy } from 'react'
import { useTranslation } from 'react-i18next'
import { ModalShell } from '@/components/ui/modal-shell'

const DomainDiagnosePanel = lazy(() =>
  import('./DomainDiagnosePanel').then((m) => ({
    default: m.DomainDiagnosePanel,
  })),
)

export function DomainDiagnoseDialog({
  domain,
  onClose,
}: {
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
      title={t('diagnose.title', { domain })}
      subtitle={t('diagnose.description')}
      focusBody
    >
      <div className="grid gap-4">
        <Suspense fallback={null}>
          <DomainDiagnosePanel domain={domain} />
        </Suspense>
      </div>
    </ModalShell>
  )
}
