import { useTranslation } from 'react-i18next'
import { ModalShell } from '@/components/ui/modal-shell'
import type { ComposeDeployResponse } from '../../queries/compose'
import { TemplateAccessCard } from './TemplateAccessCard'
import { TemplateDeployProgress } from './TemplateDeployProgress'

export interface TemplateDeployResultProps {
  result: ComposeDeployResponse | null
  templateId?: string
  onClose: () => void
}

/** Shown after a one-click template deploy so the generated logins are not lost. */
export function TemplateDeployResult({
  result,
  templateId,
  onClose,
}: TemplateDeployResultProps) {
  const { t } = useTranslation('templates')
  const main = result?.services[0]
  return (
    <ModalShell
      open={result !== null && main !== undefined}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="md"
      title={t('result.title', { name: result?.app_id ?? '' })}
      subtitle={t('result.services', { count: result?.services.length ?? 0 })}
      focusBody
    >
      <div className="grid gap-4">
        {result ? (
          <TemplateDeployProgress appId={result.app_id} onNavigate={onClose} />
        ) : null}
        {main ? (
          <TemplateAccessCard
            app={main}
            templateId={templateId}
            onNavigate={onClose}
          />
        ) : null}
      </div>
    </ModalShell>
  )
}
