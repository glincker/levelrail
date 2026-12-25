import { useTranslation } from 'react-i18next'
import { InfoGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { ModalShell } from '@/components/ui/modal-shell'
import { landingService } from '../../lib/templateLanding'
import type {
  ComposeDeployResponse,
  ComposeNotice,
} from '../../queries/compose'
import { TemplateAccessCard } from './TemplateAccessCard'
import { TemplateDeployProgress } from './TemplateDeployProgress'

/** What the server wants the operator to know, such as an app that is open before its setup. */
export function DeployNotices({
  notices,
}: Readonly<{ notices?: ComposeNotice[] }>) {
  return notices?.map((notice) => (
    <Alert key={notice.message}>
      {notice.level === 'warning' ? (
        <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
      ) : (
        <InfoGlassIcon className="text-tone-info" size="1.4em" />
      )}
      <AlertDescription>{notice.message}</AlertDescription>
    </Alert>
  ))
}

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
  const main = result ? landingService(result) : undefined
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
        <DeployNotices notices={result?.notices} />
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
