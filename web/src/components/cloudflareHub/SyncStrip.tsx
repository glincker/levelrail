import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { CfApiError } from '../../queries/cloudflareApi'
import { formatRelativeTime } from '../../lib/relativeTime'
import {
  inventoryKeys,
  isSyncRunning,
  useStartSync,
  useSyncState,
} from '../../queries/cloudflareInventory'

const TOO_SOON = 'sync_too_soon'

// Counts down whole seconds from the server's Retry-After with a timeout chain, never an interval.
function useCooldown(error: Error | null): number {
  const [left, setLeft] = useState(0)
  const [seen, setSeen] = useState<Error | null>(null)
  // A new 429 restarts the count; adjusting during render avoids an extra effect pass.
  if (error !== seen) {
    setSeen(error)
    if (error instanceof CfApiError && error.code === TOO_SOON) {
      setLeft(error.retryAfterSec ?? 1)
    }
  }
  useEffect(() => {
    if (left <= 0) return
    const id = window.setTimeout(() => setLeft((n) => n - 1), 1000)
    return () => window.clearTimeout(id)
  }, [left])
  return left
}

// Compact status line with a Sync now button; renders nothing without an inventory store.
export function SyncStrip({ canWrite }: Readonly<{ canWrite: boolean }>) {
  const { t } = useTranslation('cloudflareHub')
  const queryClient = useQueryClient()
  const state = useSyncState(true)
  const start = useStartSync()
  const running = isSyncRunning(state.data)
  const cooldown = useCooldown(start.error)
  const wasRunning = useRef(false)

  // A finished run means fresh counts, chips and drift, so refetch them once.
  useEffect(() => {
    if (wasRunning.current && !running) {
      void queryClient.invalidateQueries({ queryKey: inventoryKeys.summary })
      void queryClient.invalidateQueries({ queryKey: inventoryKeys.drift })
      void queryClient.invalidateQueries({
        queryKey: ['cloudflare', 'inventory', 'list'],
      })
    }
    wasRunning.current = running
  }, [running, queryClient])

  if (!state.data) return null
  const failed = state.data.runs.find((r) => r.status === 'error' && r.error)
  const tooSoon =
    start.error instanceof CfApiError && start.error.code === TOO_SOON
  const message = tooSoon ? undefined : (start.error?.message ?? failed?.error)
  const last = state.data.last_synced_at
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
      <span aria-live="polite">
        {running
          ? t('sync.running')
          : last
            ? t('sync.last', { when: formatRelativeTime(last) })
            : t('sync.never')}
      </span>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={!canWrite || running || start.isPending || cooldown > 0}
        onClick={() => start.mutate()}
      >
        {cooldown > 0 ? t('sync.wait', { count: cooldown }) : t('sync.now')}
      </Button>
      {message ? (
        <span role="alert" className="text-destructive">
          {t('sync.failed', { message })}
        </span>
      ) : null}
    </div>
  )
}

// ref: e951b807edae
