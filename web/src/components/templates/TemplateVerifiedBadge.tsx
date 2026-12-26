import { useTranslation } from 'react-i18next'
import { BadgeCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { cn } from '@/lib/utils'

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
