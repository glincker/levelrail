import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { CopyButton } from '@/components/ui/copy-button'
import { Skeleton } from '@/components/ui/skeleton'
import { forwardingQueryOptions } from '../../queries/domainReach'

/** ForwardingValues draws each router rule as outside port to inside address and port. */
export function ForwardingValues() {
  const { t } = useTranslation('domainReach')
  const { data, isLoading, error } = useQuery(forwardingQueryOptions())
  if (isLoading) return <Skeleton className="h-20 w-full" />
  if (error || !data) {
    return (
      <p role="alert" className="text-sm text-tone-danger">
        {error?.message}
      </p>
    )
  }
  return (
    <ul aria-label={t('forward.title')} className="space-y-1">
      {data.rows.map((r) => {
        const target = `${r.internal_address ?? '?'}:${r.internal_port}`
        const label = `${r.protocol} ${r.external_port} -> ${target}`
        return (
          <li
            key={r.name}
            className="flex items-center gap-3 rounded-md bg-muted/40 px-3 py-2 font-mono text-sm"
          >
            <span className="w-10 font-semibold">{r.external_port}</span>
            <ArrowRightGlassIcon
              className="size-5 text-muted-foreground"
              aria-hidden="true"
            />
            <span className="min-w-0 flex-1 break-all">{target}</span>
            <CopyButton
              value={target}
              variant="ghost"
              aria-label={t('forward.copy', { value: label })}
            />
          </li>
        )
      })}
    </ul>
  )
}

// ref: c044778651d8
