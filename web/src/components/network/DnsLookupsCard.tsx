import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { scrollIfHashed } from '../../lib/paletteFields'
import { useDnsStats, type DnsCounters } from '../../queries/dnsStats'
import { LoadError } from '../LoadError'

const failures = (c: DnsCounters) => c.nxdomain + c.refused

/** Lookup counts per app, failing apps first. It shows counts, never names looked up. */
export function DnsLookupsCard() {
  const { t } = useTranslation('network')
  const query = useDnsStats()
  if (query.isPending) return null
  if (query.isError && !query.data) {
    return (
      <LoadError
        title={t('dnsLookups.loadError')}
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    )
  }
  const { enabled, apps } = query.data
  const rows = [...(apps ?? [])].sort(
    (a, b) => failures(b) - failures(a) || b.queries - a.queries,
  )
  const failing = rows.filter((r) => r.app !== 'unknown' && failures(r) > 0)
  return (
    <Card id="dns-lookups" ref={scrollIfHashed}>
      <CardHeader>
        <CardTitle>{t('dnsLookups.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {enabled ? null : (
          <div className="space-y-2">
            <p className="text-muted-foreground">{t('dnsLookups.off')}</p>
            <Link
              to="/settings/security-runtime"
              className={buttonVariants({ variant: 'outline', size: 'sm' })}
            >
              {t('dnsLookups.openSettings')}
            </Link>
          </div>
        )}
        {enabled && rows.length === 0 ? (
          <p className="text-muted-foreground">{t('dnsLookups.empty')}</p>
        ) : null}
        {failing.length > 0 ? (
          <p className="text-tone-warning">
            {t('dnsLookups.failing', {
              apps: failing.map((r) => r.app).join(', '),
            })}
          </p>
        ) : null}
        {rows.length > 0 ? (
          <div className="overflow-x-auto">
            <table className="w-full text-left tabular-nums [&_td+td]:pl-3 [&_th+th]:pl-3">
              <thead className="text-xs text-muted-foreground">
                <tr>
                  <th className="py-1 font-medium">{t('dnsLookups.app')}</th>
                  <th className="py-1 text-right font-medium">
                    {t('dnsLookups.queries')}
                  </th>
                  <th className="py-1 text-right font-medium">
                    {t('dnsLookups.nxdomain')}
                  </th>
                  <th className="py-1 text-right font-medium">
                    {t('dnsLookups.refused')}
                  </th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.app} className="border-t border-border">
                    <td className="py-1 break-all">
                      {r.app === 'unknown' ? t('dnsLookups.unknown') : r.app}
                    </td>
                    <td className="py-1 text-right">{r.queries}</td>
                    <td
                      className={cn(
                        'py-1 text-right',
                        r.nxdomain > 0 && 'text-tone-warning',
                      )}
                    >
                      {r.nxdomain}
                    </td>
                    <td
                      className={cn(
                        'py-1 text-right',
                        r.refused > 0 && 'text-tone-warning',
                      )}
                    >
                      {r.refused}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: c01c2e257628
