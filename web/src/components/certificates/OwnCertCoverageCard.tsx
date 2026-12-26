import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { LoadMore } from '@/components/ui/load-more'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { ingressSettingsQueryOptions } from '../../queries/domains'
import { ownCertCoverageQueryOptions } from '../../queries/tlsLibrary'

const PAGE = 50

export function OwnCertCoverageCard() {
  const { t } = useTranslation('ownCerts')
  const coverage = useQuery(ownCertCoverageQueryOptions())
  const ingress = useQuery(ingressSettingsQueryOptions())
  const [shown, setShown] = useState(PAGE)
  if (coverage.isError)
    return (
      <section className="min-w-0 rounded-lg border border-border bg-card p-4">
        <LoadError
          title={t('coverage.title')}
          error={coverage.error}
          onRetry={() => void coverage.refetch()}
        />
      </section>
    )
  if (!coverage.isSuccess) return null
  const hosts = coverage.data.hosts ?? []
  const uncovered = coverage.data.uncovered ?? []
  const dashboard = ingress.data?.primary_domain?.toLowerCase()
  return (
    <section
      aria-labelledby="own-cert-coverage"
      className="min-w-0 space-y-3 rounded-lg border border-border bg-card p-4"
    >
      <h2 id="own-cert-coverage" className="text-sm font-semibold">
        {t('coverage.title')}
      </h2>
      {coverage.data.enabled ? null : (
        <p className="text-sm text-tone-warning">{t('coverage.disabled')}</p>
      )}
      {hosts.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('coverage.empty')}</p>
      ) : (
        <div className="overflow-x-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t('coverage.host')}</TableHead>
                <TableHead>{t('coverage.servedBy')}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {hosts.slice(0, shown).map((row) => (
                <TableRow key={row.host}>
                  <TableCell className="break-all">
                    {row.host}
                    {row.host === dashboard ? (
                      <span className="ml-2 text-xs text-muted-foreground">
                        {t('coverage.dashboard')}
                      </span>
                    ) : null}
                  </TableCell>
                  <TableCell>
                    {row.source === 'library'
                      ? (row.cert_name ?? row.cert_id)
                      : t(`coverage.source.${row.source}`)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
          <LoadMore
            loaded={Math.min(shown, hosts.length)}
            total={hosts.length}
            loading={false}
            onLoadMore={() => {
              setShown((n) => n + PAGE)
            }}
          />
        </div>
      )}
      <div className="space-y-1 text-sm">
        <h3 className="font-medium">{t('coverage.uncovered')}</h3>
        <p className="break-all text-muted-foreground">
          {uncovered.length > 0
            ? uncovered.join(', ')
            : t('coverage.allCovered')}
        </p>
      </div>
    </section>
  )
}

// ref: 73d4e711a96d
