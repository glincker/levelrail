import { useTranslation } from 'react-i18next'
import {
  KeyGlassIcon,
  LayoutDashboardGlassIcon,
  LinkGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useCloudflareConnected } from '@/hooks/useCloudflareSource'
import { useCloudflareZones } from '@/queries/cloudflareZones'

// Matched against the account's zones, since names like example.co.uk cannot be split by label.
function zoneOf(hostname: string, zones: readonly { name: string }[]): string {
  const matches = zones
    .map((z) => z.name)
    .filter((z) => hostname === z || hostname.endsWith(`.${z}`))
  return matches.sort((a, b) => b.length - a.length)[0] ?? ''
}

export function NextSteps({ hostname }: Readonly<{ hostname?: string }>) {
  const { t } = useTranslation('cloudflareTunnel')
  const connected = useCloudflareConnected()
  const zones = useCloudflareZones(connected).data?.zones ?? []
  const zone = hostname ? zoneOf(hostname, zones) : ''
  const links = [
    {
      key: 'dashboard',
      Icon: LayoutDashboardGlassIcon,
      href: zone
        ? `/domains?tunnelZone=${encodeURIComponent(zone)}`
        : '/domains',
    },
    { key: 'app', Icon: LinkGlassIcon, href: '/apps' },
    { key: 'twoFactor', Icon: KeyGlassIcon, href: '/settings/account' },
    {
      key: 'access',
      Icon: ShieldCheckGlassIcon,
      href: '/hubs/cloudflare?tab=access',
    },
  ]
  return (
    <nav aria-label={t('next.title')}>
      <ul className="flex flex-wrap gap-2">
        {links.map(({ key, href, Icon }) => (
          <li key={key}>
            <Button
              variant="outline"
              nativeButton={false}
              render={<a href={href} />}
            >
              <Icon size="1.4em" aria-hidden="true" />
              {t(`next.${key}`)}
            </Button>
          </li>
        ))}
      </ul>
    </nav>
  )
}
