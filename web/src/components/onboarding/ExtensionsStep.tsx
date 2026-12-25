import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  LoaderGlassIcon,
  PuzzleGlassIcon,
  SearchGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { cn } from '@/lib/utils'
import {
  useMarketplace,
  type MarketplaceEntry,
} from '../../queries/pluginMarketplace'
import { AuthInput, AuthInputAction } from '../auth/AuthInput'
import { BrandTile } from '../BrandLogoBadge'
import { MarketplaceInstallDialog } from '../plugins/MarketplaceInstallDialog'
import {
  useExtensionInstalls,
  type ExtensionInstall,
} from './extensionInstalls'
import { rise } from './rise'

const SHOWN = 6

const keyOf = (e: MarketplaceEntry) => `${e.source_id}/${e.id}`

function ExtensionCard({
  entry,
  install,
  index,
  onPick,
}: {
  entry: MarketplaceEntry
  install: ExtensionInstall | undefined
  index: number
  onPick: () => void
}) {
  const { t } = useTranslation(['onboarding', 'plugins'])
  const installing = install?.status === 'pending'
  const failed = install?.status === 'error' && !entry.installed
  return (
    <li
      className={cn(
        'flex min-w-0 gap-3 rounded-2xl bg-foreground/4 p-4',
        rise(index),
      )}
    >
      <BrandTile name={entry.icon} label={entry.name} size="lg" />
      <div className="min-w-0 flex-1 space-y-1">
        <div className="flex min-w-0 items-center gap-2">
          <TruncatedText
            as="span"
            text={entry.name}
            className="truncate text-base font-semibold"
          />
          {entry.verified ? (
            <Badge variant="success">{t('plugins:marketplace.verified')}</Badge>
          ) : null}
        </div>
        <p className="line-clamp-2 text-sm text-muted-foreground">
          {entry.summary}
        </p>
        {failed ? (
          <p role="alert" className="text-sm text-destructive wrap-anywhere">
            {install.error}
          </p>
        ) : null}
        {!entry.compatible && !entry.installed ? (
          <p className="text-sm text-muted-foreground">
            {t('plugins:marketplace.needsNewer', {
              version: entry.min_version,
            })}
          </p>
        ) : null}
      </div>
      <div className="shrink-0">
        {entry.installed ? (
          <span className="flex items-center gap-1.5 text-sm text-tone-success">
            <CircleCheckGlassIcon aria-hidden="true" className="size-5" />
            {t('extensions.installed')}
          </span>
        ) : installing ? (
          <span
            role="status"
            className="flex items-center gap-1.5 text-sm text-muted-foreground"
          >
            <LoaderGlassIcon
              aria-hidden="true"
              className="size-5 motion-safe:animate-spin"
            />
            {t('extensions.installing')}
          </span>
        ) : (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!entry.compatible}
            aria-label={t('extensions.addName', { name: entry.name })}
            onClick={onPick}
          >
            {t(failed ? 'errors.retry' : 'extensions.add')}
          </Button>
        )}
      </div>
    </li>
  )
}

/** ExtensionsStep approves plugins from the catalog; an approved one keeps installing while setup goes on. */
export default function ExtensionsStep() {
  const { t } = useTranslation(['onboarding', 'plugins'])
  const catalog = useMarketplace()
  const installs = useExtensionInstalls()
  const [picked, setPicked] = useState<MarketplaceEntry | null>(null)
  const [query, setQuery] = useState('')
  const installOf = (id: string) => installs.find((i) => i.id === id)
  // The request survives its dialog, so approving hands it to the background.
  if (picked && installOf(picked.id)?.status === 'pending') setPicked(null)

  if (catalog.isPending)
    return (
      <div aria-hidden="true" className="grid gap-3 sm:grid-cols-2">
        {Array.from({ length: SHOWN }, (_, i) => (
          <Skeleton key={i} className="h-24 w-full rounded-2xl" />
        ))}
      </div>
    )
  if (catalog.isError)
    return (
      <div
        role="alert"
        className="flex flex-wrap items-center justify-between gap-3 rounded-2xl bg-tone-warning-soft px-4 py-3"
      >
        <p className="text-base">{t('plugins:marketplace.loadFailed')}</p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void catalog.refetch()}
        >
          {t('errors.retry')}
        </Button>
      </div>
    )

  const entries = [...(catalog.data.entries ?? [])].sort(
    (a, b) =>
      Number(b.compatible) - Number(a.compatible) ||
      Number(b.verified) - Number(a.verified) ||
      a.name.localeCompare(b.name),
  )
  const needle = query.trim().toLowerCase()
  const hits = entries.filter((e) =>
    [e.name, e.summary, e.publisher, ...e.categories]
      .join(' ')
      .toLowerCase()
      .includes(needle),
  )
  return (
    <div className="space-y-4">
      {entries.length > SHOWN ? (
        <AuthInput
          icon={SearchGlassIcon}
          value={query}
          aria-label={t('plugins:marketplace.search')}
          placeholder={t('plugins:marketplace.search')}
          onChange={(e) => setQuery(e.target.value)}
          actions={
            query === '' ? undefined : (
              <AuthInputAction
                icon={XGlassIcon}
                label={t('field.clear')}
                onClick={() => setQuery('')}
              />
            )
          }
        />
      ) : null}
      {hits.length > 0 ? (
        <ul className="grid gap-3 sm:grid-cols-2">
          {hits.slice(0, SHOWN).map((entry, i) => (
            <ExtensionCard
              key={keyOf(entry)}
              entry={entry}
              install={installOf(entry.id)}
              index={i}
              onPick={() => setPicked(entry)}
            />
          ))}
        </ul>
      ) : (
        <div className="flex items-start gap-4 rounded-2xl bg-foreground/4 p-5">
          <PuzzleGlassIcon
            aria-hidden="true"
            className="size-10 shrink-0 text-brand"
          />
          <div className="space-y-1">
            <p className="text-base font-semibold">
              {t(
                entries.length > 0
                  ? 'plugins:marketplace.empty.title'
                  : 'extensions.noneTitle',
              )}
            </p>
            <p className="text-sm text-muted-foreground">
              {t(
                entries.length > 0
                  ? 'plugins:marketplace.empty.description'
                  : 'extensions.noneBody',
              )}
            </p>
          </div>
        </div>
      )}
      <p className="text-sm text-muted-foreground">{t('extensions.safe')}</p>
      <MarketplaceInstallDialog
        entry={picked}
        onClose={() => setPicked(null)}
      />
    </div>
  )
}

// ref: 32177d40ebe2
