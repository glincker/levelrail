import { useTranslation } from 'react-i18next'
import { BadgeCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'
import { useServiceTemplates } from '../../queries/serviceTemplates'

/** TemplateVerifiedBadge marks a template with a fresh live smoke pass, dated when known. */
export function TemplateVerifiedBadge({
  className,
  date,
}: {
  className?: string
  date?: string
}) {
  const { t } = useTranslation('templates')
  return (
    <Badge
      variant="muted"
      className={cn('gap-1 text-primary', className)}
      title={t('verified.hint')}
    >
      <BadgeCheckGlassIcon
        className="size-4.5 text-tone-success"
        aria-hidden="true"
      />
      {date ? `${t('verified.badge')} ${date}` : t('verified.badge')}
    </Badge>
  )
}

/** TemplateFailedBadge warns that the last live smoke run did not pass. */
export function TemplateFailedBadge({
  className,
  reason,
}: {
  className?: string
  reason?: string
}) {
  const { t } = useTranslation('templates')
  return (
    <Badge variant="warning" className={cn('gap-1', className)} title={reason}>
      <TriangleAlertGlassIcon className="size-4.5" aria-hidden="true" />
      {t('lastTestFailed')}
    </Badge>
  )
}

/** TemplateProofState shows the pass date or failure reason; only the list response carries the proof. */
export function TemplateProofState({
  id,
  verified,
}: {
  id: string
  verified?: boolean
}) {
  const { data } = useServiceTemplates()
  const entry = data?.find((tpl) => tpl.id === id)
  if (entry?.proof_status === 'failed') {
    return (
      <>
        <TemplateFailedBadge reason={entry.fail_reason} />
        {entry.fail_reason ? (
          <span className="text-xs wrap-anywhere text-muted-foreground">
            {entry.fail_reason}
          </span>
        ) : null}
      </>
    )
  }
  if (entry?.proven_on) {
    return <TemplateVerifiedBadge date={entry.proven_on} />
  }
  return verified ? <TemplateVerifiedBadge /> : null
}
