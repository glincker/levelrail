import { useTranslation } from 'react-i18next'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Badge } from '@/components/ui/badge'
import { SOURCE_FILTERS, type SourceFilter } from '../../lib/cloudflareSource'

export function PendingChip() {
  const { t } = useTranslation('accessSetup')
  return (
    <Badge variant="muted" role="status">
      {t('cloudflareSource.loading')}
    </Badge>
  )
}

export function SourceFilterBar({
  connected,
  source,
  onChange,
  pending,
}: Readonly<{
  connected: boolean
  source: SourceFilter
  onChange: (next: SourceFilter) => void
  pending: boolean
}>) {
  const { t } = useTranslation('accessSetup')
  if (!connected) return null
  return (
    <div className="flex flex-wrap items-center gap-2">
      <SegmentedControl
        aria-label={t('cloudflareSource.filterLabel')}
        value={source}
        onValueChange={onChange}
        options={SOURCE_FILTERS.map((value) => ({
          value,
          label: t(`cloudflareSource.${value}`),
        }))}
        className="w-64"
      />
      {pending ? <PendingChip /> : null}
    </div>
  )
}
