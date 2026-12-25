import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { StatusBadge } from '@/components/ui/status-badge'
import { TruncatedText } from '@/components/ui/TruncatedText'
import {
  useMarketplace,
  useUpdatePreview,
  type MarketplaceEntry,
} from '../../queries/pluginMarketplace'
import { SafeMarkdown } from './SafeMarkdown'

const MarketplaceInstallDialog = lazy(() =>
  import('./MarketplaceInstallDialog').then((m) => ({
    default: m.MarketplaceInstallDialog,
  })),
)

export type UpdateOutcome = 'updated' | 'failed' | 'skipped'

interface Result {
  entry: MarketplaceEntry
  outcome: UpdateOutcome
}

function Changes({
  label,
  items,
  isNew,
}: Readonly<{ label: string; items: string[]; isNew?: boolean }>) {
  const { t } = useTranslation('plugins')
  if (items.length === 0) return null
  return (
    <div className="flex flex-wrap items-center gap-2 text-sm">
      <span className="text-muted-foreground">{label}</span>
      {items.map((item) => (
        <code
          key={item}
          className="rounded bg-muted px-1 py-0.5 text-xs break-all"
        >
          {item}
        </code>
      ))}
      {isNew ? (
        <StatusBadge
          tone="warning"
          icon={TriangleAlertGlassIcon}
          label={t('review.newAbility')}
        />
      ) : null}
    </div>
  )
}

function UpdateRow({
  entry,
  onReview,
}: Readonly<{ entry: MarketplaceEntry; onReview: () => void }>) {
  const { t } = useTranslation('pluginUpdates')
  const preview = useUpdatePreview(entry)
  const pv = preview.data
  const added = [pv?.added_abilities ?? [], pv?.added_hosts ?? []] as const
  const removed = [
    pv?.removed_abilities ?? [],
    pv?.removed_hosts ?? [],
  ] as const
  const same = [...added, ...removed].every((l) => l.length === 0)
  return (
    <li className="space-y-2 border-t pt-3 first:border-t-0 first:pt-0">
      <div className="flex flex-wrap items-center gap-2">
        <div className="min-w-0 flex-1">
          <TruncatedText
            as="p"
            text={entry.name}
            className="truncate font-medium"
          />
          <p className="text-xs text-muted-foreground">
            {t('card.version', {
              from: entry.installed_version,
              to: entry.version,
            })}
          </p>
        </div>
        <Button type="button" size="sm" onClick={onReview}>
          {t('card.review')}
        </Button>
      </div>
      <div className="max-h-40 overflow-y-auto">
        {entry.changelog ? (
          <SafeMarkdown text={entry.changelog} />
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('card.noChangelog')}
          </p>
        )}
      </div>
      {preview.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {t('card.previewFailed', { message: preview.error.message })}
        </p>
      ) : pv ? (
        <div className="space-y-1">
          <Changes label={t('card.newAbilities')} items={added[0]} isNew />
          <Changes label={t('card.newHosts')} items={added[1]} isNew />
          <Changes label={t('card.removedAbilities')} items={removed[0]} />
          <Changes label={t('card.removedHosts')} items={removed[1]} />
          {same ? (
            <p className="text-sm text-muted-foreground">{t('card.same')}</p>
          ) : null}
        </div>
      ) : null}
    </li>
  )
}

export function PluginUpdatesCard() {
  const { t } = useTranslation('pluginUpdates')
  const { data, error, refetch } = useMarketplace()
  // A snapshot, so the list does not shift while plugins are reviewed one by one.
  const [queue, setQueue] = useState<{
    items: MarketplaceEntry[]
    index: number
    all: boolean
  } | null>(null)
  const [results, setResults] = useState<Result[]>([])

  const updates = (data?.entries ?? []).filter((e) => e.update_available)
  const current = queue?.items[queue.index]

  const open = (items: MarketplaceEntry[], all: boolean) => {
    setResults([])
    setQueue({ items, index: 0, all })
  }
  const done = (entry: MarketplaceEntry, outcome: UpdateOutcome) => {
    setResults((r) => [...r, { entry, outcome }])
    setQueue((q) => (q ? { ...q, index: q.index + 1 } : q))
  }

  if (error) {
    return (
      <Alert variant="destructive">
        <AlertDescription className="space-y-2">
          <p>{t('card.loadFailed', { message: error.message })}</p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void refetch()}
          >
            {t('card.retry')}
          </Button>
        </AlertDescription>
      </Alert>
    )
  }
  if (updates.length === 0 && results.length === 0 && !current) return null

  return (
    <Card>
      <CardContent className="space-y-3 pt-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="font-medium">
            {t('card.title', { count: updates.length })}
          </h2>
          {updates.length > 1 ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => open(updates, true)}
            >
              {t('card.updateAll')}
            </Button>
          ) : null}
        </div>
        {results.length > 0 ? (
          <div role="status" className="space-y-1">
            <p className="text-sm font-medium">{t('card.results')}</p>
            <ul className="space-y-0.5">
              {results.map((r) => (
                <li
                  key={`${r.entry.source_id}/${r.entry.id}`}
                  className="text-sm break-words"
                >
                  {r.entry.name}:{' '}
                  {t(`card.outcome.${r.outcome}`, { version: r.entry.version })}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        <ul className="space-y-3">
          {updates.map((e) => (
            <UpdateRow
              key={`${e.source_id}/${e.id}`}
              entry={e}
              onReview={() => open([e], false)}
            />
          ))}
        </ul>
      </CardContent>
      {current ? (
        <Suspense fallback={null}>
          <MarketplaceInstallDialog
            entry={current}
            onClose={() => setQueue(null)}
            queue={
              queue?.all
                ? {
                    position: queue.index + 1,
                    total: queue.items.length,
                    onDone: (outcome) => done(current, outcome),
                  }
                : undefined
            }
          />
        </Suspense>
      ) : null}
    </Card>
  )
}

// ref: 1e15b97e48c8
