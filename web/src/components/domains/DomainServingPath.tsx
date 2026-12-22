import { Fragment, Suspense } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { CARD_SURFACE } from '@/components/ui/card'
import { STANDALONE_SCOPE } from '../../lib/standaloneDomain'
import { appDetailQueryOptions } from '../../queries/apps'
import { domainDetailQueryOptions } from '../../queries/domainDetail'
import { useNodeListOptional } from '../../queries/nodes'

interface Stop {
  id: string
  name: string
  role?: string
  offline?: boolean
}

function Path({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('domainProxy')
  const { data: app } = useQuery(appDetailQueryOptions(appName))
  const { data: nodes } = useNodeListOptional()
  if (!app) return null

  // Ingress runs on the control server only, so it answers wherever the app is.
  const remote = !app.node_is_local
  const local = nodes?.find((n) => n.is_local)?.name
  const answering =
    (remote ? local : app.node_name) || t('servingPath.controlServer')
  const appServer = app.node_name || t('servingPath.unknownServer')
  const stops: Stop[] = [
    { id: 'internet', name: t('servingPath.internet') },
    {
      id: 'answers',
      name: answering,
      role: t(remote ? 'servingPath.answers' : 'servingPath.answersRuns'),
    },
    ...(remote
      ? [
          {
            id: 'runs',
            name: appServer,
            role: t('servingPath.runs'),
            offline: app.node_offline,
          },
        ]
      : []),
    { id: 'app', name: appName, role: t('servingPath.app') },
  ]

  return (
    <section
      aria-label={t('servingPath.label')}
      className={cn(CARD_SURFACE, 'px-4 py-3 text-sm')}
    >
      <ol className="flex flex-wrap items-center gap-x-2 gap-y-1">
        {stops.map((stop, i) => (
          <Fragment key={stop.id}>
            {i > 0 ? (
              <li aria-hidden="true">
                <ArrowRightGlassIcon className="size-4.5 text-muted-foreground" />
              </li>
            ) : null}
            <li className="flex min-w-0 items-baseline gap-1.5">
              <span className="font-medium break-all">{stop.name}</span>
              {stop.role ? (
                <span className="text-xs text-muted-foreground">
                  {stop.role}
                </span>
              ) : null}
              {stop.offline ? (
                <Badge variant="destructive">{t('servingPath.offline')}</Badge>
              ) : null}
            </li>
          </Fragment>
        ))}
      </ol>
      {remote ? (
        <p className="mt-1 text-xs text-muted-foreground">
          {t('servingPath.remoteNote', {
            answering,
            server: appServer,
          })}
        </p>
      ) : null}
    </section>
  )
}

// Which server answers for an app's domain, and where the request goes next.
export function DomainServingPath({ appName }: Readonly<{ appName: string }>) {
  if (!appName || appName === STANDALONE_SCOPE) return null
  return (
    <Suspense fallback={null}>
      <Path appName={appName} />
    </Suspense>
  )
}

// The aggregated domain page only knows the hostname, so resolve its app first.
export function HostServingPath({ hostname }: Readonly<{ hostname: string }>) {
  const { data } = useQuery(domainDetailQueryOptions(hostname))
  return <DomainServingPath appName={data?.app?.name ?? ''} />
}

// ref: a91d7527faad
