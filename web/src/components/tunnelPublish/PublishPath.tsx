import { useTranslation } from 'react-i18next'
import {
  BoxGlassIcon,
  CableGlassIcon,
  GlobeGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon } from '../BrandIcon'
import { PathDiagram, type PathState } from '../kit/PathDiagram'

export function PublishPath({
  app,
  hostname,
  tunnel,
  service,
  state,
}: Readonly<{
  app: string
  hostname: string
  tunnel?: string
  service?: string
  /** Idle until published, then what the reachability check said. */
  state: PathState
}>) {
  const { t } = useTranslation('tunnelPublish')
  return (
    <PathDiagram
      label={t('path.label')}
      stops={[
        {
          id: 'visitor',
          label: t('path.visitor'),
          detail: hostname,
          icon: <GlobeGlassIcon className="size-6" />,
          state,
        },
        {
          id: 'cloudflare',
          label: t('path.cloudflare'),
          icon: <BrandIcon name="cloudflare" className="size-7" />,
          state,
        },
        {
          id: 'tunnel',
          label: t('path.tunnel'),
          detail: tunnel,
          icon: <CableGlassIcon className="size-6" />,
          state,
        },
        {
          id: 'server',
          label: t('path.server'),
          detail: service,
          icon: <ServerGlassIcon className="size-6" />,
          state,
        },
        {
          id: 'app',
          label: t('path.app'),
          detail: app,
          icon: <BoxGlassIcon className="size-6" />,
          state,
        },
      ]}
    />
  )
}
