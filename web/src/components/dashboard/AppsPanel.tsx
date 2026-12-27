import { lazy, Suspense, useDeferredValue, useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ExternalLinkGlassIcon,
  LayoutGridGlassIcon,
  ListGlassIcon,
  SearchGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { SkeletonList } from '@/components/kit'
import { LoadError } from '@/components/LoadError'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'
import type { AppListEntry } from '../../types/appDetail'
import { sortApps } from '../../lib/dashboardApps'
import { AppStatusText } from '../apps/AsleepStatus'
import { useEnvironmentScope } from '../../lib/environmentScope'
import { appPanelQueryOptions } from '../../queries/appPages'
import { useDomainUrl } from '../overview/useAppUrl'
import { AppLogo } from '../apps/AppMetaChips'
import { NewAppMenu } from '../NewAppMenu'
import { FLOATING_CARD } from './cardStyle'
import { clearScope, useScopeName } from './useScopeName'
import { Button } from '@/components/ui/button'
import { TruncatedText } from '@/components/ui/TruncatedText'

const FailureReason = lazy(() =>
  import('../apps/AppFailure').then((m) => ({ default: m.FailureReason })),
)

// The home route prefetches this exact page size, so it must stay shared.
export const HOME_APPS_SHOWN = 12
const SHOWN = HOME_APPS_SHOWN
const VIEW_KEY = 'dashboard.apps.view'
type View = 'grid' | 'list'

function readView(): View {
  try {
    return window.localStorage.getItem(VIEW_KEY) === 'list' ? 'list' : 'grid'
  } catch {
    return 'grid'
  }
}

function imageTag(image: string): string {
  const tag = image.split('@')[0]?.split(':')[1]
  return tag ?? 'latest'
}

function AppTile({ app, list }: { app: AppListEntry; list: boolean }) {
  const { t } = useTranslation('dashboard')
  const domain = app.domains?.[0]
  const domainUrl = useDomainUrl(Boolean(domain))
  return (
    <li
      className={cn(
        'group/app relative flex items-center gap-3 rounded-lg bg-muted/70 p-3 transition-colors hover:bg-muted',
        list && 'rounded-none bg-transparent hover:bg-muted/50',
      )}
    >
      <AppLogo image={app.image} />
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <Link
          to="/apps/$name"
          params={{ name: app.name }}
          className="text-sm font-medium wrap-anywhere text-foreground after:absolute after:inset-0"
        >
          {app.name}
        </Link>
        <span className="flex min-w-0 items-center gap-2">
          <AppStatusText app={app} />
          {/* Above the tile's link overlay so a clipped value can be revealed. */}
          <TruncatedText
            as="span"
            text={domain ?? imageTag(app.image)}
            className="relative z-10 font-mono text-xs text-muted-foreground"
          />
        </span>
        {app.status.variant === 'destructive' ? (
          <span className="relative z-10 flex min-w-0 items-center gap-2">
            <Suspense fallback={null}>
              <FailureReason status={app.status} name={app.name} />
            </Suspense>
          </span>
        ) : null}
      </span>
      <Button
        size="icon-sm"
        variant="ghost"
        className="relative z-10 shrink-0 pointer-coarse:size-11"
        aria-label={t('apps.logs', { name: app.name })}
        nativeButton={false}
        render={<Link to="/apps/$name/logs" params={{ name: app.name }} />}
      >
        <TerminalGlassIcon size="1.4em" />
      </Button>
      {domain ? (
        <Button
          size="icon-sm"
          variant="outline"
          className="relative z-10 shrink-0 pointer-coarse:size-11"
          aria-label={t('apps.open', { domain })}
          nativeButton={false}
          render={
            <a href={domainUrl(domain)} target="_blank" rel="noreferrer" />
          }
        >
          <ExternalLinkGlassIcon size="1.4em" />
        </Button>
      ) : null}
    </li>
  )
}

export function AppsPanel() {
  const { t } = useTranslation('dashboard')
  useEnvironmentScope()
  const scopeName = useScopeName()
  const [query, setQuery] = useState('')
  const q = useDeferredValue(query.trim())
  const { data, isPending, error, refetch } = useQuery(
    appPanelQueryOptions(SHOWN, q),
  )
  const [view, setView] = useState<View>(readView)
  const apps = data?.items
  const total = data?.total ?? 0
  const rows = useMemo(() => sortApps(apps ?? []), [apps])
  const pick = (next: View) => {
    setView(next)
    try {
      window.localStorage.setItem(VIEW_KEY, next)
    } catch {
      // Storage can be blocked; the choice then lasts for this visit only.
    }
  }
  const list = view === 'list'
  return (
    <section
      aria-label={t('apps.title')}
      className={cn('space-y-3 p-4 sm:p-5', FLOATING_CARD)}
    >
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight) text-foreground">
          {t('apps.title')}
        </h2>
        <div className="flex items-center gap-2">
          <span className="relative">
            <SearchGlassIcon
              aria-hidden="true"
              className="pointer-events-none absolute top-1/2 left-2 size-5 -translate-y-1/2 text-muted-foreground"
            />
            <Input
              value={query}
              onChange={(e) => {
                setQuery(e.target.value)
              }}
              placeholder={t('apps.search')}
              aria-label={t('apps.search')}
              className="h-8 w-44 pl-9"
            />
          </span>
          {(['grid', 'list'] as const).map((v) => (
            <button
              key={v}
              type="button"
              aria-pressed={view === v}
              aria-label={t(`apps.view.${v}`)}
              onClick={() => {
                pick(v)
              }}
              className={cn(
                'rounded-md border border-transparent p-1.5 text-muted-foreground transition-colors hover:bg-muted/50 hover:text-foreground',
                view === v &&
                  'border-state-accent bg-state-selected text-foreground',
              )}
            >
              {v === 'grid' ? (
                <LayoutGridGlassIcon className="size-5" />
              ) : (
                <ListGlassIcon className="size-5" />
              )}
            </button>
          ))}
        </div>
      </div>
      {isPending ? (
        <SkeletonList rows={3} />
      ) : error && !data ? (
        <LoadError error={error} onRetry={() => void refetch()} />
      ) : total === 0 && q === '' && scopeName !== '' ? (
        <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 rounded-lg bg-muted/40 p-4">
          <div className="min-w-0 space-y-1">
            <p className="text-sm font-medium text-foreground">
              {t('apps.emptyScopedTitle', { scope: scopeName })}
            </p>
            <p className="text-sm text-muted-foreground">
              {t('apps.emptyScopedBody')}
            </p>
          </div>
          <div className="flex items-center gap-2">
            <NewAppMenu />
            <Button size="sm" variant="ghost" onClick={clearScope}>
              {t('apps.emptyScopedClear')}
            </Button>
          </div>
        </div>
      ) : rows.length === 0 ? (
        <div className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground">
          <p>{t('apps.none')}</p>
          {q !== '' ? (
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                setQuery('')
              }}
            >
              {t('apps.clearSearch')}
            </Button>
          ) : null}
        </div>
      ) : (
        <ul
          className={cn(
            list
              ? 'divide-y divide-border'
              : 'grid grid-cols-[repeat(auto-fill,minmax(min(100%,16rem),1fr))] gap-2',
          )}
        >
          {rows.slice(0, SHOWN).map((app) => (
            <AppTile key={app.name} app={app} list={list} />
          ))}
        </ul>
      )}
      {total > SHOWN ? (
        <Link
          to="/apps"
          className="block text-xs text-muted-foreground hover:text-foreground"
        >
          {t('apps.viewAll', { count: total })}
        </Link>
      ) : null}
    </section>
  )
}
