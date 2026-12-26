import { lazy, Suspense, useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  RefreshCwGlassIcon,
  SearchGlassIcon,
  StoreGlassIcon,
} from '@thesvg/ui-react'
import { BrandTile } from '@/components/BrandLogoBadge'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { toast } from '@/components/ui/toast'
import { useActionFeedbackT } from '@/lib/useActionFeedbackT'
import { cn } from '@/lib/utils'
import {
  marketplaceKeys,
  useMarketplace,
  useRefreshMarketplace,
  type MarketplaceEntry,
} from '../../queries/pluginMarketplace'
import { MarketplaceInstallDialog } from './MarketplaceInstallDialog'
import { MarketplaceSourcesCard, SourceProblem } from './MarketplaceSourcesCard'
import { TruncatedText } from '@/components/ui/TruncatedText'

const PluginUsesDialog = lazy(() =>
  import('./PluginUsesDialog').then((m) => ({ default: m.PluginUsesDialog })),
)

const PAGE_SIZE = 24

function matches(
  e: MarketplaceEntry,
  query: string,
  category: string,
  publisher: string,
) {
  if (category && !e.categories.includes(category)) return false
  if (publisher && e.publisher !== publisher) return false
  if (!query) return true
  const hay = `${e.id} ${e.name} ${e.summary} ${e.publisher}`.toLowerCase()
  return hay.includes(query.toLowerCase())
}

function EntryCard({
  entry,
  onInstall,
  onUninstall,
}: Readonly<{
  entry: MarketplaceEntry
  onInstall: (e: MarketplaceEntry) => void
  onUninstall: (e: MarketplaceEntry) => void
}>) {
  const { t } = useTranslation('plugins')
  return (
    <Card>
      <CardContent className="flex h-full flex-col gap-3 pt-4">
        <div className="flex items-start gap-3">
          <BrandTile name={entry.icon} label={entry.name} size="sm" />
          <div className="min-w-0 flex-1">
            <TruncatedText
              as="p"
              text={entry.name}
              className="truncate font-medium"
            />
            <p className="truncate text-xs text-muted-foreground">
              {t('publisher', { publisher: entry.publisher })} · {entry.version}
            </p>
          </div>
          {entry.verified ? (
            <Badge variant="success">
              <CircleCheckGlassIcon
                className="text-tone-success"
                size="1.4em"
                aria-hidden="true"
              />
              {t('marketplace.verified')}
            </Badge>
          ) : null}
        </div>
        <p className="text-sm text-muted-foreground">{entry.summary}</p>
        <p className="text-xs text-muted-foreground">
          {t('marketplace.abilitiesSummary', {
            abilities: entry.abilities.join(', '),
          })}
        </p>
        <div className="mt-auto flex flex-wrap items-center gap-2">
          {entry.update_available ? (
            <>
              <Badge variant="warning">
                {t('marketplace.updateAvailable', {
                  version: entry.version,
                })}
              </Badge>
              <Button type="button" size="sm" onClick={() => onInstall(entry)}>
                {t('marketplace.update')}
              </Button>
            </>
          ) : entry.installed ? (
            <Badge variant="muted">
              {t('marketplace.installedState', {
                version: entry.installed_version,
              })}
            </Badge>
          ) : (
            <Button
              type="button"
              size="sm"
              disabled={!entry.compatible}
              onClick={() => onInstall(entry)}
            >
              {t('marketplace.install')}
            </Button>
          )}
          {entry.installed ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => onUninstall(entry)}
            >
              {t('marketplace.uninstall')}
            </Button>
          ) : null}
          {entry.compatible ? null : (
            <span className="text-xs text-destructive">
              {t('marketplace.needsNewer', { version: entry.min_version })}
            </span>
          )}
        </div>
      </CardContent>
    </Card>
  )
}

export function MarketplaceTab() {
  const { t } = useTranslation('plugins')
  const { t: tu } = useTranslation('pluginUpdates')
  const { data, isLoading, error, refetch } = useMarketplace()
  const tf = useActionFeedbackT()
  const refresh = useRefreshMarketplace()
  const qc = useQueryClient()
  const [query, setQuery] = useState('')
  // Deep links pass ?category= so a form can open the list already filtered.
  const [picked, setCategory] = useState<string | null>(null)
  const [publisher, setPublisher] = useState('')
  const [shown, setShown] = useState(PAGE_SIZE)
  const [installing, setInstalling] = useState<MarketplaceEntry | null>(null)
  const [uninstalling, setUninstalling] = useState<MarketplaceEntry | null>(
    null,
  )

  const entries = data?.entries
  const categories = useMemo(
    () => [...new Set((entries ?? []).flatMap((e) => e.categories))].sort(),
    [entries],
  )
  const wanted = new URLSearchParams(window.location.search).get('category')
  const category =
    picked ??
    (wanted
      ? (categories.find((c) => c.toLowerCase().startsWith(wanted)) ?? '')
      : '')
  const publishers = useMemo(
    () => [...new Set((entries ?? []).map((e) => e.publisher))].sort(),
    [entries],
  )
  const hits = useMemo(
    () => (entries ?? []).filter((e) => matches(e, query, category, publisher)),
    [entries, query, category, publisher],
  )
  const sources = data?.sources ?? []

  return (
    <div className="space-y-4">
      {sources.map((s) => (
        <SourceProblem key={s.id} source={s} />
      ))}
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-48 flex-1">
          <SearchGlassIcon
            aria-hidden="true"
            className="absolute top-2 left-2.5 size-5 text-muted-foreground"
          />
          <Input
            type="search"
            aria-label={t('marketplace.search')}
            placeholder={t('marketplace.search')}
            className="pl-8"
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
              setShown(PAGE_SIZE)
            }}
          />
        </div>
        {publishers.length > 1 ? (
          <select
            aria-label={tu('tab.publisher')}
            className="h-9 max-w-full rounded-md border bg-background px-2 text-sm"
            value={publisher}
            onChange={(e) => {
              setPublisher(e.target.value)
              setShown(PAGE_SIZE)
            }}
          >
            <option value="">{tu('tab.allPublishers')}</option>
            {publishers.map((p) => (
              <option key={p} value={p}>
                {p}
              </option>
            ))}
          </select>
        ) : null}
        <Button
          type="button"
          variant="outline"
          disabled={refresh.isPending}
          onClick={() => {
            void refresh.mutateAsync('').then(
              () =>
                toast.add({
                  title: tf('marketplaceRechecked'),
                  type: 'success',
                }),
              () => {},
            )
          }}
        >
          <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
          {refresh.isPending
            ? t('marketplace.rechecking')
            : t('marketplace.recheck')}
        </Button>
      </div>
      {categories.length > 0 ? (
        <div
          className="flex flex-wrap gap-2"
          role="group"
          aria-label={t('marketplace.categories')}
        >
          {['', ...categories].map((c) => (
            <button
              key={c || 'all'}
              type="button"
              aria-pressed={category === c}
              onClick={() => {
                setCategory(c)
                setShown(PAGE_SIZE)
              }}
              className={cn(
                'rounded-full border px-3 py-0.5 text-xs',
                category === c
                  ? 'border-state-selected-border bg-state-selected text-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {c === '' ? t('marketplace.allCategories') : c}
            </button>
          ))}
        </div>
      ) : null}
      {error ? (
        <Alert variant="destructive">
          <AlertTitle>{t('marketplace.loadFailed')}</AlertTitle>
          <AlertDescription className="space-y-2">
            <p>{error.message}</p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void refetch()}
            >
              {t('marketplace.retry')}
            </Button>
          </AlertDescription>
        </Alert>
      ) : isLoading ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          <Skeleton className="h-36" />
          <Skeleton className="h-36" />
          <Skeleton className="h-36" />
        </div>
      ) : hits.length === 0 ? (
        <EmptyState
          className="gap-2 border-0 bg-transparent py-4"
          icon={<StoreGlassIcon className="size-6" />}
          title={t(
            sources.length === 0
              ? 'marketplace.noSources.title'
              : 'marketplace.empty.title',
          )}
          description={t(
            sources.length === 0
              ? 'marketplace.noSources.description'
              : 'marketplace.empty.description',
          )}
        />
      ) : (
        <>
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {hits.slice(0, shown).map((e) => (
              <EntryCard
                key={`${e.source_id}/${e.id}`}
                entry={e}
                onInstall={setInstalling}
                onUninstall={setUninstalling}
              />
            ))}
          </div>
          {hits.length > shown ? (
            <Button
              type="button"
              variant="outline"
              onClick={() => setShown((n) => n + PAGE_SIZE)}
            >
              {t('marketplace.showMore', { count: hits.length - shown })}
            </Button>
          ) : null}
        </>
      )}
      <MarketplaceSourcesCard sources={sources} />
      <MarketplaceInstallDialog
        entry={installing}
        onClose={() => setInstalling(null)}
      />
      {uninstalling ? (
        <Suspense fallback={null}>
          <PluginUsesDialog
            name={uninstalling.id}
            action="remove"
            onClose={() => {
              void qc.invalidateQueries({ queryKey: marketplaceKeys.catalog })
              setUninstalling(null)
            }}
          />
        </Suspense>
      ) : null}
    </div>
  )
}
