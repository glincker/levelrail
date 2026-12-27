import { useTranslation } from 'react-i18next'
import { formatAbsolute } from '../../lib/dateFormat'
import {
  isPeerOffline,
  useServerLinkPeerStatus,
  type ServerLinkPeerApp,
} from '../../queries/serverLinks'
import type { StatusState } from '../kit/tone'
import { StatusShape } from '../kit/StatusShape'

type Health = 'down' | 'degraded' | 'unknown' | 'stopped' | 'healthy'

// Problems first.
const ORDER: Health[] = ['down', 'degraded', 'unknown', 'stopped', 'healthy']

const SHAPE: Record<Health, StatusState> = {
  down: 'failed',
  degraded: 'degraded',
  unknown: 'pending',
  stopped: 'stopped',
  healthy: 'healthy',
}

const DEPLOY = ['running', 'succeeded', 'failed'] as const

const healthOf = (value: string): Health =>
  ORDER.find((h) => h === value) ?? 'unknown'

function PeerApp({ app }: Readonly<{ app: ServerLinkPeerApp }>) {
  const { t } = useTranslation('serverLinks')
  const health = healthOf(app.health)
  const deploy = DEPLOY.find((d) => d === app.last_deploy_result)
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1 py-1 break-all">
      <span className="flex items-center gap-1.5">
        <StatusShape state={SHAPE[health]} />
        {t(`peer.health.${health}`)}
      </span>
      <span className="font-mono">
        {app.project} / {app.name}
      </span>
      {app.version ? (
        <span className="text-muted-foreground">{app.version}</span>
      ) : null}
      {deploy ? (
        <span className="text-muted-foreground">
          {t(`peer.deploy.${deploy}`)}
          {app.last_deploy_at
            ? ` · ${formatAbsolute(app.last_deploy_at)}`
            : null}
        </span>
      ) : null}
    </li>
  )
}

export function PeerApps({ id }: Readonly<{ id: string }>) {
  const { t } = useTranslation('serverLinks')
  const { data, error, isPending, dataUpdatedAt } = useServerLinkPeerStatus(id)
  const apps = [...(data?.apps ?? [])].sort(
    (a, b) =>
      ORDER.indexOf(healthOf(a.health)) - ORDER.indexOf(healthOf(b.health)),
  )
  return (
    <section aria-label={t('peer.title')} className="basis-full text-xs">
      <h3 className="font-semibold">
        {t('peer.title')}{' '}
        <span className="font-normal text-muted-foreground">
          {t('peer.reported')}
          {data?.server_version
            ? ` · ${t('peer.serverVersion', { version: data.server_version })}`
            : null}
        </span>
      </h3>
      {isPending ? <p>{t('loading')}</p> : null}
      {error ? (
        <p role="alert" className="text-destructive">
          {isPeerOffline(error) ? t('peer.unreachable') : error.message}
        </p>
      ) : null}
      {error && data ? (
        <p className="text-muted-foreground">
          {t('peer.stale', {
            at: formatAbsolute(new Date(dataUpdatedAt)),
          })}
        </p>
      ) : null}
      {data && apps.length === 0 ? (
        <p className="text-muted-foreground">{t('peer.none')}</p>
      ) : null}
      {apps.length > 0 ? (
        <ul className="max-h-60 overflow-y-auto">
          {apps.map((app) => (
            <PeerApp key={`${app.project}/${app.name}`} app={app} />
          ))}
        </ul>
      ) : null}
      {data?.truncated ? (
        <p className="text-muted-foreground">{t('peer.truncated')}</p>
      ) : null}
    </section>
  )
}

// ref: 558d5a2866f1
