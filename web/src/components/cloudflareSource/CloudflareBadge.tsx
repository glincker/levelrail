import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { BrandIcon } from '../BrandIcon'
import { isCloudflareRow, type SourceFields } from '../../lib/cloudflareSource'

// Label comes from the row's source field, never from a provider string, so
// mock "cloudflare" provider zones stay distinct from real Cloudflare rows.
export function CloudflareBadge({
  row,
  withHubLink = false,
}: Readonly<{ row: SourceFields; withHubLink?: boolean }>) {
  const { t } = useTranslation('accessSetup')
  if (!isCloudflareRow(row)) return null
  return (
    <span className="inline-flex items-center gap-1.5">
      <Badge variant="muted" title={t('cloudflareSource.badgeTip')}>
        <BrandIcon name="cloudflare" className="size-3" />
        {t('cloudflareSource.badge')}
        <span className="sr-only">{t('cloudflareSource.badgeTip')}</span>
      </Badge>
      {withHubLink && row.zone_id ? (
        <Link
          to="/hubs/cloudflare"
          search={{ tab: 'dns', zone: row.zone_id }}
          className="text-xs text-muted-foreground underline-offset-2 hover:underline max-sm:-my-2 max-sm:inline-flex max-sm:min-h-8 max-sm:items-center"
        >
          {t('cloudflareSource.hubLink')}
        </Link>
      ) : null}
    </span>
  )
}
