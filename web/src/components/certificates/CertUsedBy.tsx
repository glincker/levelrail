import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { LoadError } from '@/components/LoadError'
import { domainsQueryOptions } from '../../queries/domains'
import { TruncatedText } from '@/components/ui/TruncatedText'

// CertUsedBy is the Used by chip; opening it lists each served host with its
// app, loading the domain list only on first open.
export function CertUsedBy({
  hosts,
  dashboardHost,
  label,
}: {
  hosts: string[]
  dashboardHost: string | undefined
  label: string
}) {
  const { t } = useTranslation('ownCerts')
  const [open, setOpen] = useState(false)
  const {
    data: domains,
    error,
    refetch,
  } = useQuery({
    ...domainsQueryOptions(),
    enabled: open,
  })
  const appOf = new Map(
    (domains ?? []).map((d) => [d.domain.toLowerCase(), d.service_name]),
  )
  const dash = dashboardHost?.toLowerCase()
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <button
            type="button"
            className="inline-flex h-5 shrink-0 items-center gap-1 rounded-full border border-border px-2 text-xs font-medium text-tone-success tabular-nums hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            aria-label={t('usedBy.open', { label })}
          />
        }
      >
        {label}
      </PopoverTrigger>
      <PopoverContent className="w-72 p-2">
        <p className="px-1 pb-1 text-xs font-medium text-muted-foreground">
          {t('usedBy.title')}
        </p>
        {error ? (
          <div className="px-1 pb-2">
            <LoadError error={error} onRetry={() => void refetch()} />
          </div>
        ) : null}
        <ul className="max-h-64 space-y-0.5 overflow-y-auto">
          {hosts.map((h) => {
            const app = appOf.get(h.toLowerCase())
            return (
              <li
                key={h}
                className="flex items-center justify-between gap-2 rounded px-1 py-1 text-xs"
              >
                <TruncatedText
                  as="span"
                  text={h}
                  className="truncate font-mono"
                />
                {h.toLowerCase() === dash ? (
                  <span className="shrink-0 text-muted-foreground">
                    {t('usedBy.dashboard')}
                  </span>
                ) : app ? (
                  <Link
                    to="/apps/$name/domains"
                    params={{ name: app }}
                    className="shrink-0 text-primary hover:underline"
                  >
                    {app}
                  </Link>
                ) : null}
              </li>
            )
          })}
        </ul>
      </PopoverContent>
    </Popover>
  )
}

// ref: 50fd10277e83
