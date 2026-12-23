import { useTranslation } from 'react-i18next'
import {
  KeyGlassIcon,
  LayoutDashboardGlassIcon,
  LinkGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'

/** The zone a routed hostname belongs to, for prefilling the next forms. */
function zoneOf(hostname: string): string {
  const labels = hostname.split('.')
  return labels.length > 2 ? labels.slice(1).join('.') : hostname
}

export function NextSteps({ hostname }: Readonly<{ hostname?: string }>) {
  const { t } = useTranslation('cloudflareTunnel')
  const zone = hostname ? zoneOf(hostname) : ''
  const links = [
    {
      key: 'dashboard',
      Icon: LayoutDashboardGlassIcon,
      href: zone
        ? `/domains?tunnelZone=${encodeURIComponent(zone)}`
        : '/domains',
    },
    { key: 'app', Icon: LinkGlassIcon, href: '/domains' },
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
