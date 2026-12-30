import {
  EyeGlassIcon,
  EyeOffGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { LoadError } from './LoadError'
import { useCompactSettings } from './domains/compactSettings'
import {
  useDomainSearchVisibility,
  useSetDomainSearchVisibility,
} from '../queries/domainSearchVisibility'

export function DomainSearchVisibilityControl({
  appName,
  domain,
}: {
  appName: string
  domain: string
}) {
  const { t } = useTranslation('domains')
  const { data, isLoading, error, refetch } = useDomainSearchVisibility(
    appName,
    domain,
  )
  const set = useSetDomainSearchVisibility(appName, domain)
  const compact = useCompactSettings()

  if (isLoading) {
    return (
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/30 p-3"
        aria-hidden="true"
      >
        <Skeleton className="h-5 w-28 rounded-full" />
        <Skeleton className="h-7 w-32" />
      </div>
    )
  }

  if (!data && error) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }

  const hidden = data?.hidden ?? false
  const help = hidden
    ? t('searchVisibility.hiddenHelp', { domain })
    : t('searchVisibility.visibleHelp')
  return (
    <div
      title={compact ? help : undefined}
      className={cn(
        'text-sm',
        compact
          ? 'py-1.5 [&_[data-slot=badge]]:border-0 [&_[data-slot=badge]]:bg-transparent [&_[data-slot=badge]]:px-0'
          : 'rounded-md border border-border bg-muted/30 p-3',
      )}
    >
      <div className="flex items-center justify-between gap-2">
        {hidden ? (
          <Badge variant="warning" className="shrink-0">
            <EyeOffGlassIcon className="size-4.5" />
            {t('searchVisibility.hiddenBadge')}
          </Badge>
        ) : (
          <Badge variant="muted" className="shrink-0">
            <EyeGlassIcon className="size-4.5" />
            {t('searchVisibility.visibleBadge')}
          </Badge>
        )}
        <Button
          type="button"
          size="sm"
          variant={compact ? 'ghost' : 'outline'}
          disabled={set.isPending}
          onClick={() => {
            set.mutate(!hidden)
          }}
        >
          {hidden ? t('searchVisibility.show') : t('searchVisibility.hide')}
        </Button>
      </div>
      {compact ? null : (
        <p className="mt-2 text-xs text-muted-foreground">{help}</p>
      )}
      {set.isError ? (
        <Alert variant="destructive" className="mt-2">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{set.error.message}</AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}
