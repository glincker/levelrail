import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useIsFetching, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { formatRelativeTime } from '../../lib/relativeTime'
import { CF_STALE_MS } from '../../queries/cloudflareQueryOptions'
import {
  pickUpdatedAt,
  useCfFreshness,
} from '../../queries/cloudflareFreshness'
import { useCloudflareHub } from '../../queries/cloudflareHub'

const TICK_MS = 30_000
const CF_ROOTS = [['cloudflare'], ['cloudflare-hub']] as const

// Shows when the data last loaded, a quiet marker while it refreshes, and a manual refresh.
export function HubFreshness() {
  const { t } = useTranslation('cloudflareHub')
  const qc = useQueryClient()
  const hub = useCloudflareHub()
  const busy =
    useIsFetching({ queryKey: ['cloudflare'] }) +
      useIsFetching({ queryKey: ['cloudflare-hub'] }) >
    0
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), TICK_MS)
    return () => window.clearInterval(id)
  }, [])
  const fresh = useCfFreshness()
  const degraded = fresh.degraded
  // One quiet retry per degraded answer: Retry-After if sent, else the slow cache window.
  useEffect(() => {
    if (!degraded) return
    const wait = fresh.retryAfterSec
      ? fresh.retryAfterSec * 1000
      : CF_STALE_MS.slow
    const id = window.setTimeout(() => {
      for (const queryKey of CF_ROOTS) void qc.invalidateQueries({ queryKey })
    }, wait)
    return () => window.clearTimeout(id)
  }, [degraded, fresh, qc])
  if (!hub.data) return null
  const updatedAt = pickUpdatedAt(fresh, hub.dataUpdatedAt)
  const at = updatedAt
    ? formatRelativeTime(new Date(updatedAt).toISOString(), now)
    : ''
  return (
    <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
      {degraded ? <span role="status">{t('freshness.degraded')}</span> : null}
      <span role="status" aria-live="polite">
        {busy ? (
          <span className="motion-safe:animate-pulse">
            {t('freshness.updating')}
          </span>
        ) : at ? (
          t('freshness.updated', { when: at })
        ) : null}
      </span>
      <Button
        type="button"
        size="sm"
        variant="ghost"
        disabled={busy}
        aria-label={t('freshness.refreshLabel')}
        onClick={() => {
          for (const queryKey of CF_ROOTS)
            void qc.invalidateQueries({ queryKey })
        }}
      >
        {t('freshness.refresh')}
      </Button>
    </div>
  )
}
