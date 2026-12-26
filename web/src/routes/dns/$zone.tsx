import { createFileRoute, useRouter } from '@tanstack/react-router'
import type { ErrorComponentProps } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { ZoneDetail } from '../../components/dns/ZoneDetail'
import { isSourceFilter, type SourceFilter } from '../../lib/cloudflareSource'
import { dnsRecordsQueryOptions, dnsZoneQueryOptions } from '../../queries/dns'

export const Route = createFileRoute('/dns/$zone')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { source?: SourceFilter } =>
    isSourceFilter(search.source) ? { source: search.source } : {},
  loader: ({ context: { queryClient }, params: { zone } }) =>
    Promise.all([
      queryClient.ensureQueryData(dnsZoneQueryOptions(zone)),
      queryClient.ensureQueryData(dnsRecordsQueryOptions(zone)),
    ]),
  component: ZoneRoute,
  pendingComponent: () => <TableSkeleton columnCount={6} rowCount={8} />,
  errorComponent: ZoneError,
})

function ZoneRoute() {
  const { zone } = Route.useParams()
  return <ZoneDetail zoneRef={zone} />
}

function ZoneError({ error }: ErrorComponentProps) {
  const { t } = useTranslation('dns')
  const router = useRouter()
  return (
    <LoadError
      title={t('zone.loadFailed')}
      error={error}
      onRetry={() => void router.invalidate()}
    />
  )
}
