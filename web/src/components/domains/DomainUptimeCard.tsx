import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { deriveMonitorState } from '@/lib/monitors'
import { useAbilities } from '../../hooks/useAbilities'
import { useCreateMonitor, useMonitors } from '../../queries/monitors'
import type { Monitor } from '../../types/monitor'
import { MonitorAlertNotice } from '../monitors/MonitorAlertNotice'
import { ProtectedMonitorFix } from '../monitors/ProtectedMonitorFix'
import { DetailCard } from './DomainDetailParts'
import { useDomainUrl } from '../overview/useAppUrl'

// Same values the monitor form starts with.
export const INTERVAL_SECONDS = 60
export const TIMEOUT_MS = 5000

function watches(m: Monitor, domain: string): boolean {
  if (m.kind !== 'http' || !m.url) return false
  try {
    return new URL(m.url).hostname === domain.toLowerCase()
  } catch {
    return false
  }
}

// Hidden while monitors are off (null list) or unreadable.
export function DomainUptimeCard({ domain }: { domain: string }) {
  const { t } = useTranslation('monitors')
  const { can } = useAbilities()
  const { data } = useMonitors()
  if (!Array.isArray(data) || domain.startsWith('*')) return null
  const found = data.find((m) => watches(m, domain))
  if (!found && !can('write')) return null
  const state = found ? deriveMonitorState(found, undefined) : undefined

  return (
    <DetailCard title={t('uptimeCard.title')}>
      {found && state ? (
        <>
          <p className="flex flex-wrap items-center gap-2 text-sm">
            <span className="break-all">{found.name}</span>
            <Badge variant={state === 'down' ? 'destructive' : 'muted'}>
              {t(`state.${state}`)}
            </Badge>
          </p>
          {state === 'down' && can('write') ? (
            <ProtectedMonitorFix monitor={found} />
          ) : null}
          <MonitorAlertNotice monitors={[found]} />
        </>
      ) : (
        <WatchButton domain={domain} />
      )}
    </DetailCard>
  )
}

function WatchButton({ domain }: { domain: string }) {
  const { t } = useTranslation('monitors')
  const create = useCreateMonitor()
  const toUrl = useDomainUrl()
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={create.isPending}
        onClick={() => {
          create.mutate({
            name: domain,
            kind: 'http',
            url: toUrl(domain),
            interval_seconds: INTERVAL_SECONDS,
            timeout_ms: TIMEOUT_MS,
          })
        }}
      >
        {t('uptimeCard.watch')}
      </Button>
      {create.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('form.error', { message: create.error.message })}
        </p>
      ) : null}
    </>
  )
}

// ref: 60a5ab0bec8e
