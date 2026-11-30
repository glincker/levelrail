import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { formatAbsoluteTime, formatRelativeTime } from '@/lib/relativeTime'
import type { ClusterHealth } from '../../types/clusters'

export function AgentStatus({ health }: Readonly<{ health: ClusterHealth }>) {
  const { t } = useTranslation('clusters')
  const connected = health.agent_connected === true
  const relay = health.relay_class ?? ''
  const seen = health.agent_last_seen

  return (
    <div
      role="group"
      aria-label={t('agent.status.title')}
      className="flex w-full flex-wrap items-center gap-x-4 gap-y-1"
    >
      <span className="text-xs font-semibold text-muted-foreground">
        {t('agent.status.title')}
      </span>
      <Badge variant={connected ? 'success' : 'warning'}>
        {connected
          ? t('agent.status.connected')
          : t('agent.status.notConnected')}
      </Badge>
      {health.agent_version ? (
        <span>
          {t('agent.status.version')}{' '}
          <span className="font-medium tabular-nums">
            {health.agent_version}
          </span>
        </span>
      ) : null}
      <span title={seen ? formatAbsoluteTime(seen) : undefined}>
        {seen
          ? t('agent.status.lastSeen', { when: formatRelativeTime(seen) })
          : t('agent.status.neverSeen')}
      </span>
      {relay === 'agent_offline' ? (
        <p className="w-full text-xs text-muted-foreground">
          {t('agent.offline')} {t('agent.offlineHint')}
        </p>
      ) : relay === 'pending' || relay === 'agent_unsupported' ? (
        <p className="w-full text-xs text-muted-foreground">
          {t(`agent.status.relay.${relay}`)}
        </p>
      ) : relay !== '' && relay !== 'ok' ? (
        <p className="w-full text-xs text-muted-foreground">
          {t('agent.status.relay.other', { class: relay })}
        </p>
      ) : null}
    </div>
  )
}
