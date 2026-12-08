import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { ApiError } from '../lib/apiError'
import {
  auditAnchorKeyQueryOptions,
  auditAnchorStatusQueryOptions,
} from '../queries/auditLog'
import { formatDateTime } from '@/lib/formatDate'

function Stat({ label, value }: { label: string; value: number }) {
  return (
    <span className="inline-flex items-baseline gap-1">
      <span className="text-muted-foreground">{label}</span>
      <span className="font-medium tabular-nums">{value}</span>
    </span>
  )
}

export function AuditAnchorCard() {
  const { t } = useTranslation('auditLog')
  const { data, error } = useQuery(auditAnchorStatusQueryOptions())
  const { data: key } = useQuery(auditAnchorKeyQueryOptions())

  if (error instanceof ApiError && [403, 404].includes(error.status)) {
    return null
  }
  if (!data) return null

  return (
    <section
      aria-label={t('anchor.title')}
      className="space-y-2 rounded-lg border bg-card px-3 py-2 text-sm"
    >
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
        <span className="inline-flex items-center gap-1.5 font-medium">
          <ShieldCheckGlassIcon size="1.2em" aria-hidden="true" />
          {t('anchor.title')}
        </span>
        {data.enabled ? (
          <>
            <Badge variant="success">{t('anchor.exporting')}</Badge>
            <span className="text-muted-foreground">
              {data.last_exported_at
                ? `${t('anchor.lastExported', { seq: data.last_exported_seq })} ${t('anchor.at', { time: formatDateTime(new Date(data.last_exported_at)) })}`
                : t('anchor.never')}
            </span>
            <Stat label={t('anchor.exported')} value={data.exported} />
            <Stat label={t('anchor.failed')} value={data.failed} />
            <Stat label={t('anchor.dropped')} value={data.dropped} />
            <Stat label={t('anchor.queued')} value={data.queued} />
          </>
        ) : (
          <>
            <Badge variant="muted">{t('anchor.off')}</Badge>
            <span className="text-muted-foreground">{t('anchor.offHint')}</span>
            <Link
              to="/settings/security-runtime"
              className={buttonVariants({ variant: 'link', size: 'sm' })}
            >
              {t('anchor.offLink')}
            </Link>
          </>
        )}
      </div>
      {key ? (
        <p className="flex flex-wrap items-baseline gap-x-2 text-xs text-muted-foreground">
          <span>{t('anchor.signingKey')}</span>
          <code className="break-all font-mono" title={key.public_key}>
            {key.fingerprint}
          </code>
          <span>{t('anchor.keyId', { id: key.key_id })}</span>
        </p>
      ) : null}
      {data.enabled && data.last_error ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon size="1.2em" aria-hidden="true" />
          <AlertTitle>{t('anchor.lastError')}</AlertTitle>
          <AlertDescription>
            {data.last_error}
            {data.last_error_at
              ? ` ${t('anchor.at', { time: formatDateTime(new Date(data.last_error_at)) })}`
              : ''}
          </AlertDescription>
        </Alert>
      ) : null}
    </section>
  )
}
