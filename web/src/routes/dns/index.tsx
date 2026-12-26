import { createFileRoute, useRouter } from '@tanstack/react-router'
import type { ErrorComponentProps } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { ZonesPage } from '../../components/dns/ZonesPage'
import { dnsZonesQueryOptions } from '../../queries/dns'
import { isSourceFilter, type SourceFilter } from '../../lib/cloudflareSource'

export const Route = createFileRoute('/dns/')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { source?: SourceFilter } =>
    isSourceFilter(search.source) ? { source: search.source } : {},
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(dnsZonesQueryOptions()),
  component: ZonesPage,
  pendingComponent: () => <TableSkeleton columnCount={4} rowCount={5} />,
  errorComponent: DnsError,
})

function DnsError({ error }: ErrorComponentProps) {
  const { t } = useTranslation('dns')
  const router = useRouter()
  return (
    <LoadError
      title={t('page.loadFailed')}
      error={error}
      onRetry={() => void router.invalidate()}
    />
  )
}
