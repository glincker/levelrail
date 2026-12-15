import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useCloudflareOverview } from '../../queries/cloudflareOverview'
import { useCloudflareZones } from '../../queries/cloudflareZones'
import { useCloudflareConnected } from '../../hooks/useCloudflareSource'

// Real Cloudflare state for the "domain with DNS" and tunnel cards, from the
// hub caches, with the next step as a link into the matching hub tab.
export function CloudflareReachNote({
  mode,
}: Readonly<{ mode: 'domain' | 'tunnel' }>) {
  const { t } = useTranslation('accessSetup')
  const connected = useCloudflareConnected()
  const zones = useCloudflareZones(connected && mode === 'domain')
  const overview = useCloudflareOverview(connected && mode === 'tunnel')

  let status: React.ReactNode = null
  let tab: 'dns' | 'tunnels' = 'dns'
  let action = t('cloudflareSource.reach.openDns')
  if (!connected) {
    action = t('cloudflareSource.connect')
  } else if (mode === 'domain') {
    const count = zones.data?.zones.length
    if (count !== undefined) {
      status = (
        <Badge variant={count > 0 ? 'success' : 'muted'}>
          {t('cloudflareSource.reach.zones', { count })}
        </Badge>
      )
    }
  } else {
    tab = 'tunnels'
    action = t('cloudflareSource.reach.openTunnels')
    const health = overview.data?.health?.status
    if (health) {
      status = (
        <Badge variant={health === 'ok' ? 'success' : 'warning'}>
          {health === 'ok'
            ? t('cloudflareSource.reach.tunnelOk')
            : t('cloudflareSource.reach.tunnelAttention')}
        </Badge>
      )
    }
  }

  return (
    <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      {status}
      <Button
        size="xs"
        variant="outline"
        render={
          connected ? (
            <Link to="/hubs/cloudflare" search={{ tab }} />
          ) : (
            <Link to="/hubs/cloudflare" />
          )
        }
        nativeButton={false}
      >
        {action}
      </Button>
    </div>
  )
}
