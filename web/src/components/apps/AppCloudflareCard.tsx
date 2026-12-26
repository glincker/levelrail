import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Card, CardContent } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useAppCloudflare,
  type AppCfHostname,
} from '../../queries/appCloudflare'
import { isCfUnavailable } from '../../queries/cloudflareApi'
import { LoadError } from '../LoadError'

const CHIP =
  'rounded-full bg-muted px-2.5 py-0.5 text-xs font-medium text-foreground transition-colors duration-150 hover:bg-accent focus-visible:outline-2 focus-visible:outline-ring motion-reduce:transition-none'
const CHIP_WARN =
  'bg-tone-warning-soft text-tone-warning hover:bg-tone-warning-soft'

function HostRow({ h }: Readonly<{ h: AppCfHostname }>) {
  const { t } = useTranslation('cloudflareHub')
  const chip = (
    label: string,
    search: Record<string, string>,
    warn = false,
  ) => (
    <li key={label}>
      <Link
        to="/hubs/cloudflare"
        search={search}
        className={cn(CHIP, warn && CHIP_WARN)}
      >
        {label}
      </Link>
    </li>
  )
  const rec = h.records[0]
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1.5 py-1.5">
      <span className="min-w-0 break-all text-sm font-medium">
        {h.hostname}
      </span>
      <ul aria-label={h.hostname} className="flex flex-wrap gap-1.5">
        {rec
          ? chip(
              t('appCard.record', {
                type: rec.type,
                proxy: h.proxied ? t('appCard.proxied') : t('appCard.dnsOnly'),
              }),
              { tab: 'dns', zone: h.zone_id, q: h.hostname },
            )
          : null}
        {h.tunnel
          ? chip(t('appCard.tunnel', { name: h.tunnel.name }), {
              tab: 'tunnels',
              id: h.tunnel.id,
            })
          : null}
        {h.cache
          ? chip(
              h.cache.development_mode
                ? t('appCard.cacheDev')
                : t('appCard.cache'),
              { tab: 'cache', zone: h.zone_id },
            )
          : null}
        {h.access_app
          ? chip(t('appCard.access', { name: h.access_app.name }), {
              tab: 'access',
              id: h.access_app.id,
            })
          : null}
        {h.cert
          ? chip(
              t(`appCard.cert.${h.cert.kind}`),
              { tab: 'certificates', q: h.hostname },
              h.cert.warn,
            )
          : null}
      </ul>
    </li>
  )
}

export default function AppCloudflareCard({
  appId,
}: Readonly<{ appId: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const isRoot = useIsRoot()
  const q = useAppCloudflare(appId)
  if (q.isPending) return <Skeleton className="h-16 rounded-xl" />
  // 404 and 501 mean the feature is not there, so the card stays hidden.
  if (q.isError) {
    return isCfUnavailable(q.error) ? null : (
      <LoadError error={q.error} onRetry={() => void q.refetch()} />
    )
  }
  const data = q.data
  if (!data.connected) {
    return isRoot ? (
      <p className="text-sm text-muted-foreground">
        {t('appCard.notConnected')}{' '}
        <Link
          to="/hubs/cloudflare"
          className="font-medium text-foreground underline underline-offset-2"
        >
          {t('appCard.connect')}
        </Link>
      </p>
    ) : null
  }
  if (data.hostnames.length === 0) return null
  return (
    <Card>
      <CardContent className="grid gap-1 p-4">
        <h2 className="text-xs font-medium text-muted-foreground">
          {t('appCard.title')}
        </h2>
        <ul className="divide-y divide-border">
          {data.hostnames.map((h) => (
            <HostRow key={h.hostname} h={h} />
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

// ref: ee2b21d3787f
