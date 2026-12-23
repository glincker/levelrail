import { useTranslation } from 'react-i18next'
import { CircleAlertGlassIcon } from '@thesvg/ui-react'
import { Summary } from '@/components/ui/summary'
import type { AcmeFailure } from '../queries/domainCheck'
import { BriefText } from '@/components/ui/brief-text'

// Why a certificate is missing or stuck, in the CA's own words, with the
// one concrete step that usually fixes it.
export function AcmeFailureHint({
  failure,
  compact = false,
}: {
  failure: AcmeFailure
  compact?: boolean
}) {
  const { t } = useTranslation('domains')
  return (
    <div
      role="status"
      className="space-y-1 rounded-md border border-destructive/30 bg-destructive/5 p-2 text-sm"
    >
      <p className="flex items-center gap-1.5 font-medium text-foreground">
        <CircleAlertGlassIcon
          className="size-5 shrink-0 text-tone-danger"
          aria-hidden="true"
        />
        {failure.renewal ? t('acme.renewalTitle') : t('acme.title')}
      </p>
      {compact ? null : (
        <details className="break-words text-muted-foreground">
          <Summary className="rounded-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none">
            {t('acme.caError')}
          </Summary>
          <code className="font-mono">{failure.error}</code>
        </details>
      )}
      <BriefText
        text={t(`acme.action.${failure.action}`)}
        className="text-foreground"
      />
    </div>
  )
}
