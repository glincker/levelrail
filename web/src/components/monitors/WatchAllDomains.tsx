import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import { domainsQueryOptions } from '../../queries/domains'
import { useCreateMonitor } from '../../queries/monitors'
import type { Monitor } from '../../types/monitor'
import { INTERVAL_SECONDS, TIMEOUT_MS } from '../domains/DomainUptimeCard'

function hostOf(url: string): string {
  try {
    return new URL(url).hostname
  } catch {
    return ''
  }
}

/** One confirm adds a monitor for every domain nothing watches yet. */
export function WatchAllDomains({ monitors }: { monitors: Monitor[] }) {
  const { can } = useAbilities()
  if (!can('write')) return null
  return <WatchAll monitors={monitors} />
}

function WatchAll({ monitors }: { monitors: Monitor[] }) {
  const { t } = useTranslation('healthFix')
  const { data } = useQuery(domainsQueryOptions())
  const create = useCreateMonitor()
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const watched = new Set(
    monitors.map((m) => (m.kind === 'http' && m.url ? hostOf(m.url) : '')),
  )
  const hosts = [
    ...new Set(
      (Array.isArray(data) ? data : []).map((d) => d.domain.toLowerCase()),
    ),
  ].filter((h) => !h.startsWith('*') && !watched.has(h))
  if (hosts.length === 0 && !open) return null

  const run = async () => {
    setBusy(true)
    setError(null)
    let added = 0
    for (const host of hosts) {
      try {
        await create.mutateAsync({
          name: host,
          kind: 'http',
          url: `https://${host}`,
          interval_seconds: INTERVAL_SECONDS,
          timeout_ms: TIMEOUT_MS,
        })
        added += 1
      } catch (e) {
        // The first refusal is likely to repeat, so stop there.
        const message = e instanceof Error ? e.message : String(e)
        setError(t('watch.failed', { name: host, message }))
        setBusy(false)
        return
      }
    }
    setBusy(false)
    setOpen(false)
    toast.add({ title: t('watch.done', { count: added }), type: 'success' })
  }

  return (
    <>
      <Button
        type="button"
        size="sm"
        onClick={() => {
          setError(null)
          setOpen(true)
        }}
      >
        {t('watch.button', { count: hosts.length })}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('watch.title', { count: hosts.length })}
        description={t('watch.description')}
        confirmLabel={t('watch.confirm')}
        pendingLabel={t('watch.pending')}
        pending={busy}
        error={error}
        onConfirm={() => {
          void run()
        }}
      >
        <ul className="max-h-48 overflow-y-auto font-mono text-xs break-all">
          {hosts.map((h) => (
            <li key={h}>{h}</li>
          ))}
        </ul>
      </ConfirmDialog>
    </>
  )
}

// ref: a5f8d4047263
