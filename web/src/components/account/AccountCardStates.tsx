import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Badge } from '@/components/ui/badge'
import { InfoTip } from '@/components/ui/info-tip'

/** One sign-in method: what it is, its state at a glance and one action. */
export function SecurityRow({
  id,
  icon,
  title,
  info,
  badge,
  hint,
  actions,
  children,
}: {
  id?: string
  icon: ReactNode
  title: string
  info?: ReactNode
  badge?: { label: string; on: boolean }
  hint?: ReactNode
  actions?: ReactNode
  children?: ReactNode
}) {
  return (
    <div id={id} className="scroll-mt-24 space-y-3 py-3 first:pt-0 last:pb-0">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
        <span
          aria-hidden="true"
          className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground [&_svg]:size-5"
        >
          {icon}
        </span>
        <div className="min-w-0 flex-1 basis-40">
          <div className="flex flex-wrap items-center gap-x-2">
            <h3 className="text-sm font-medium">{title}</h3>
            {info ? <InfoTip label={title}>{info}</InfoTip> : null}
            {badge ? (
              <Badge variant={badge.on ? 'success' : 'muted'}>
                {badge.label}
              </Badge>
            ) : null}
          </div>
          {hint ? (
            <div className="text-xs break-words text-muted-foreground">
              {hint}
            </div>
          ) : null}
        </div>
        <div className="ml-auto flex flex-wrap items-center justify-end gap-2">
          {actions}
        </div>
      </div>
      {children}
    </div>
  )
}

export function CardLoading({ rows = 2 }: { rows?: number }) {
  const { t } = useTranslation('settings')
  return (
    <div
      className="space-y-2"
      role="status"
      aria-label={t('accountPage.loading')}
    >
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} className="h-10 w-full" />
      ))}
    </div>
  )
}

export function CardError({
  onRetry,
  retrying = false,
}: {
  onRetry: () => void
  retrying?: boolean
}) {
  const { t } = useTranslation('settings')
  return (
    <Alert variant="destructive">
      <TriangleAlertGlassIcon
        className="text-tone-warning"
        size="1.7em"
        aria-hidden="true"
      />
      <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
        <span>{t('accountPage.loadError')}</span>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={retrying}
          onClick={onRetry}
        >
          {t('accountPage.retry')}
        </Button>
      </AlertDescription>
    </Alert>
  )
}
