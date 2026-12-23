import { useTranslation } from 'react-i18next'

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
      href: zone
        ? `/domains?tunnelZone=${encodeURIComponent(zone)}`
        : '/domains',
    },
    { key: 'app', href: '/domains' },
    { key: 'twoFactor', href: '/settings/account' },
    { key: 'access', href: '/hubs/cloudflare?tab=access' },
  ]
  return (
    <nav aria-label={t('next.title')} className="space-y-2">
      <h3 className="text-sm font-semibold">{t('next.title')}</h3>
      <ul className="grid gap-2 sm:grid-cols-2">
        {links.map((l) => (
          <li key={l.key}>
            <a
              href={l.href}
              className="block rounded-lg border border-border p-3 text-sm font-medium text-foreground hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
            >
              {t(`next.${l.key}`)}
            </a>
          </li>
        ))}
      </ul>
    </nav>
  )
}
