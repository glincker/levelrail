import { useEffect, useRef } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { formatRelativeTime } from '../../lib/relativeTime'
import {
  inventoryKeys,
  isSyncRunning,
  useStartSync,
  useSyncState,
} from '../../queries/cloudflareInventory'

// Compact status line with a Sync now button; renders nothing without an inventory store.
export function SyncStrip({ canWrite }: Readonly<{ canWrite: boolean }>) {
  const { t } = useTranslation('cloudflareHub')
  const queryClient = useQueryClient()
  const state = useSyncState(true)
  const start = useStartSync()
  const running = isSyncRunning(state.data)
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
  const message = start.error?.message ?? failed?.error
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
        disabled={!canWrite || running || start.isPending}
        onClick={() => start.mutate()}
      >
        {t('sync.now')}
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
