import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon, ClockGlassIcon } from '@thesvg/ui-react'
import { RelativeTime, type Tone } from '@/components/kit'
import { TONE } from '@/components/kit/tone'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { selfUpgradeAttemptsQueryOptions } from '@/queries/selfUpgrade'
import {
  upgradeHistoryQueryOptions,
  useAckUpgrade,
  type UpgradeKind,
} from '@/queries/upgradeHistory'
import { VersionText } from './VersionText'

const LATEST = 4

const KIND_TONE: Record<UpgradeKind, Tone> = {
  installed: 'info',
  adopted: 'neutral',
  upgraded: 'success',
  rolled_back: 'warning',
  rebuilt: 'neutral',
  development: 'neutral',
  changed: 'neutral',
}

interface Entry {
  id: string
  at: string
  from: string
  to: string
  tone: Tone
  label: string
  /** Set while the change still waits for someone to acknowledge it. */
  ackId?: string
}

function EntryRow({ entry, last }: { entry: Entry; last: boolean }) {
  const { t } = useTranslation('updates')
  const ack = useAckUpgrade()
  return (
    <li className="relative flex gap-3 pb-3 last:pb-0">
      {!last ? (
        <span
          aria-hidden="true"
          className="absolute top-4 -bottom-1.5 left-1 w-px bg-border"
        />
      ) : null}
      <span
        aria-hidden="true"
        className={cn(
          'mt-1.5 size-2.25 shrink-0 rounded-full',
          TONE[entry.tone].solid,
        )}
      />
      <div className="min-w-0 flex-1">
        <p className="flex flex-wrap items-center gap-x-1.5 text-sm font-medium">
          {entry.from ? (
            <>
              <VersionText value={entry.from} />
              <ArrowRightGlassIcon
                className="size-4 shrink-0 text-muted-foreground"
                aria-label={t('selfUpgrade.to')}
              />
            </>
          ) : null}
          <VersionText value={entry.to} />
        </p>
        <p className="text-xs text-muted-foreground">
          {entry.label} · <RelativeTime at={entry.at} live />
        </p>
      </div>
      {entry.ackId ? (
        <Button
          type="button"
          size="xs"
          variant="outline"
          aria-label={t('upgradeHistory.ackAria', { version: entry.to })}
          disabled={ack.isPending}
          onClick={() =>
            ack.mutate(entry.ackId ?? '', {
              onSuccess: () =>
                toast.add({
                  title: t('upgradeHistory.acknowledgedToast'),
                  type: 'success',
                }),
              onError: (e) => toast.add({ title: e.message, type: 'error' }),
            })
          }
        >
          {t('upgradeHistory.acknowledge')}
        </Button>
      ) : null}
    </li>
  )
}

/** HistoryPanel is the latest version changes and failed attempts, newest first. */
export function HistoryPanel() {
  const { t } = useTranslation('updates')
  const history = useQuery(upgradeHistoryQueryOptions())
  const attempts = useQuery(selfUpgradeAttemptsQueryOptions(false))
  if (history.isPending) {
    return <Skeleton className="h-28 w-full" aria-hidden="true" />
  }
  if (history.isError) {
    return (
      <LoadError error={history.error} onRetry={() => void history.refetch()} />
    )
  }

  const entries: Entry[] = [
    ...history.data.entries.map((e) => ({
      id: e.id,
      at: e.occurred_at,
      from: e.from_version,
      to: e.to_version,
      tone: KIND_TONE[e.kind],
      label: t(`upgradeHistory.kind.${e.kind}`),
      ackId: e.acknowledged ? undefined : e.id,
    })),
    // A failed attempt never changed the version, so the history does not know it.
    ...(attempts.data ?? [])
      .filter((a) => a.outcome === 'failed')
      .map((a) => ({
        id: a.id,
        at: a.started_at,
        from: a.from_version,
        to: a.to_version,
        tone: 'danger' as const,
        label: t('selfUpgrade.outcome.failed'),
      })),
  ].sort((a, b) => Date.parse(b.at) - Date.parse(a.at))

  if (entries.length === 0) {
    return (
      <EmptyState
        compact
        icon={<ClockGlassIcon className="size-5" />}
        title={t('upgradeHistory.empty')}
        description={t('upgradeHistory.emptyHint')}
      />
    )
  }
  const latest = entries.slice(0, LATEST)
  const waiting = latest.filter((e) => e.ackId).length
  return (
    <div className="space-y-3">
      <ol aria-label={t('upgradeHistory.list')}>
        {latest.map((e, i) => (
          <EntryRow key={e.id} entry={e} last={i === latest.length - 1} />
        ))}
      </ol>
      {history.data.unacknowledged > waiting ? (
        <p className="text-xs text-muted-foreground">
          {t('upgradeHistory.pendingBanner', {
            count: history.data.unacknowledged,
          })}
        </p>
      ) : null}
    </div>
  )
}

// ref: cc986d939f09
