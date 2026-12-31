import { RotateCwGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { useNowTick } from '../../hooks/useNowTick'
import type {
  LogStreamConnectionState,
  LogStreamTransport,
} from '../../hooks/useLogStream'
import { formatDurationMs } from '../../lib/deployDuration'
import { useDeployDetailT } from './useDeployDetailT'
import type { DeployAttempt } from '../../types/deployAttempt'

const MIN_EARLIER_SUCCESSES = 3

// Median run time of this app's successful deploys that started before this one.
function usualDurationMs(
  attempts: DeployAttempt[],
  current: DeployAttempt,
): number | null {
  const start = Date.parse(current.started_at)
  const times = attempts
    .flatMap((a) =>
      a.status === 'succeeded' &&
      a.finished_at &&
      Date.parse(a.started_at) < start
        ? [Date.parse(a.finished_at) - Date.parse(a.started_at)]
        : [],
    )
    .sort((a, b) => a - b)
  if (times.length < MIN_EARLIER_SUCCESSES) return null
  const mid = Math.floor(times.length / 2)
  const upper = times[mid] ?? 0
  return times.length % 2 ? upper : ((times[mid - 1] ?? upper) + upper) / 2
}

/** DeployLiveStatus tells the truth about the log stream: last event, retry timer, fallback. */
export function DeployLiveStatus({
  transport,
  connectionState,
  lastEventAt,
  retryAt,
  onRetry,
  finished,
  attempt,
  attempts = [],
}: {
  transport: LogStreamTransport
  connectionState: LogStreamConnectionState
  lastEventAt: number | null
  retryAt: number | null
  onRetry: () => void
  finished: boolean
  attempt?: DeployAttempt
  attempts?: DeployAttempt[]
}) {
  const { t } = useDeployDetailT()
  const ticking = transport !== 'closed'
  const now = useNowTick(ticking)

  if (transport === 'closed') {
    return (
      <Badge variant="muted">
        {t(finished ? 'live.closed' : 'live.logComplete')}
      </Badge>
    )
  }
  if (transport === 'polling') {
    return (
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="warning">{t('live.polling')}</Badge>
        <Button variant="outline" size="sm" onClick={onRetry}>
          <RotateCwGlassIcon className="size-5" data-icon="inline-start" />
          {t('live.retryNow')}
        </Button>
      </div>
    )
  }

  const lastEvent =
    lastEventAt === null
      ? t('live.noEvents')
      : t('live.lastEvent', {
          ago: formatDurationMs(Math.max(0, now - lastEventAt)) ?? '0s',
        })

  if (connectionState === 'error') {
    const seconds =
      retryAt === null ? null : Math.max(0, Math.ceil((retryAt - now) / 1000))
    return (
      <div className="flex flex-wrap items-center gap-2">
        <Badge variant="warning">
          {t('live.reconnecting')}
          {seconds === null ? '' : `, ${t('live.reconnectIn', { seconds })}`}
          {`, ${lastEvent}`}
        </Badge>
        <Button variant="outline" size="sm" onClick={onRetry}>
          <RotateCwGlassIcon className="size-5" data-icon="inline-start" />
          {t('live.retryNow')}
        </Button>
      </div>
    )
  }

  const badge = (
    <Badge variant={connectionState === 'open' ? 'success' : 'muted'}>
      {connectionState === 'open' ? t('live.live') : t('live.connecting')}
      {`, ${lastEvent}`}
    </Badge>
  )
  if (attempt?.status !== 'running') return badge

  const elapsed =
    formatDurationMs(Math.max(0, now - Date.parse(attempt.started_at))) ?? '0s'
  const usualMs = usualDurationMs(attempts, attempt)
  const usual = usualMs === null ? null : formatDurationMs(usualMs)
  return (
    <div className="flex flex-wrap items-center gap-2">
      {badge}
      <span className="text-xs text-muted-foreground tabular-nums">
        {usual === null
          ? t('live.running', { elapsed })
          : t('live.runningUsual', { elapsed, usual })}
      </span>
    </div>
  )
}
