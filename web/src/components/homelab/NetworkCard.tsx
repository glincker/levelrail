import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { NetworkGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { buttonVariants } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { NetworkDevice } from './homelabModel'
import { Card, Dot } from './parts'

export function NetworkCard({
  devices,
}: Readonly<{ devices: NetworkDevice[] }>) {
  const { t } = useTranslation('homelab')
  return (
    <Card label={t('group.network')}>
      <div className="flex items-center gap-2">
        <NetworkGlassIcon className="size-6 shrink-0" aria-hidden="true" />
        <h2 className="flex-1 font-semibold">{t('group.network')}</h2>
        {devices.length > 0 ? <Badge variant="muted">{t('demo')}</Badge> : null}
      </div>
      {devices.length === 0 ? (
        <p className="text-muted-foreground">{t('noNetwork')}</p>
      ) : (
        <ul className="grid gap-2 sm:grid-cols-2">
          {devices.map((d) => (
            <li
              key={d.id}
              className="flex items-center gap-2 rounded-lg bg-muted/50 p-2"
            >
              <Dot tone={d.online ? 'success' : 'warning'} />
              <div className="min-w-0 flex-1">
                <p className="break-words">{d.name}</p>
                <p className="text-xs text-muted-foreground tabular-nums">
                  {t(`kind.${d.kind}`)} · {d.ip}
                </p>
              </div>
              <span className="text-xs">
                {t(d.online ? 'online' : 'offline')}
              </span>
            </li>
          ))}
        </ul>
      )}
      <Link
        to="/firewall"
        className={cn(
          buttonVariants({ size: 'sm', variant: 'outline' }),
          'mt-auto self-start',
        )}
      >
        {t('openFirewall')}
      </Link>
    </Card>
  )
}

// ref: ddea9a62ab29
