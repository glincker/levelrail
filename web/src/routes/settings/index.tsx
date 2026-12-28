import { useMemo, useRef, useState, type KeyboardEvent } from 'react'
import {
  createFileRoute,
  Link,
  useNavigate,
  useSearch as useRouteSearch,
} from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  TriangleAlertGlassIcon,
  SearchGlassIcon,
  SettingsGlassIcon,
} from '@thesvg/ui-react'
import {
  filterSettingsNav,
  mergeSettingsHits,
  useSettingsNav,
} from '../../hooks/useSettingsNav'
import { useSearch } from '../../queries/search'
import {
  filterPlatformSettings,
  PLATFORM_PAGE_PATH,
} from '../../lib/platformSettingsIndex'
import { PageBanner } from '../../components/PageBanner'
import { EmptyState } from '../../components/ui/empty-state'
import { Button } from '../../components/ui/button'
import { Input } from '../../components/ui/input'
import { Skeleton } from '../../components/ui/skeleton'
import {
  SettingsAreaCard,
  SettingsItemLink,
} from '../../components/settings/SettingsAreaCard'
import {
  parseSettingsRecent,
  SETTINGS_RECENT_KEY,
} from '../../lib/settingsRecent'
import { useStoredRaw } from '../../lib/usage/localStore'

const MAX_SHORTCUTS = 3

interface SettingsHubSearch {
  area?: string
  q?: string
}

export const Route = createFileRoute('/settings/')({
  component: SettingsHubPage,
  // The open area and the query live in the URL, so Back and links restore them.
  validateSearch: (search: Record<string, unknown>): SettingsHubSearch => ({
    ...(typeof search.area === 'string' ? { area: search.area } : {}),
    ...(typeof search.q === 'string' && search.q ? { q: search.q } : {}),
  }),
})

// Closed areas hide their pages on a phone; arrows must skip those.
function focusables(root: HTMLElement | null): HTMLElement[] {
  return Array.from(
    root?.querySelectorAll<HTMLElement>('a, button') ?? [],
  ).filter((el) => el.checkVisibility?.() !== false)
}

function SettingsHubPage() {
  const { t } = useTranslation('settings')
  const navigate = useNavigate()
  const inputRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const sections = useSettingsNav()
  const { area: openArea, q: urlQuery = '' } = useRouteSearch({
    from: '/settings/',
  })
  const recentRaw = useStoredRaw(SETTINGS_RECENT_KEY)
  const recent = useMemo(() => {
    const items = sections.flatMap((section) => section.items)
    return parseSettingsRecent(recentRaw).flatMap(
      (to) => items.find((item) => item.to === to) ?? [],
    )
  }, [recentRaw, sections])
  const [query, setText] = useState(urlQuery)
  const [seenURL, setSeenURL] = useState(urlQuery)
  // Follow the URL only when it changes from outside, not on each keystroke.
  if (urlQuery !== seenURL) {
    setSeenURL(urlQuery)
    setText(urlQuery)
  }
  const setQuery = (value: string) => {
    setText(value)
    void navigate({
      to: '/settings',
      search: {
        ...(openArea ? { area: openArea } : {}),
        ...(value ? { q: value } : {}),
      },
      replace: true,
      resetScroll: false,
    })
  }
  const q = query.trim()
  const settingHits = useSearch(
    { q: `kind:setting ${q}`, limit: 30 },
    q.length >= 2,
  )
  const visible = useMemo(() => {
    const local = filterSettingsNav(sections, query)
    if (q.length < 2) return local
    const hrefs = new Set<string>()
    for (const hit of settingHits.data?.hits ?? []) {
      if (hit.href) hrefs.add(hit.href)
    }
    return mergeSettingsHits(sections, local, hrefs)
  }, [sections, query, q, settingHits.data])

  const { t: tPlatform } = useTranslation('platformSettings')
  // Deep links to single platform settings, such as the dashboard domain.
  const shortcuts =
    q.length >= 3
      ? filterPlatformSettings(q, (id) => ({
          title: tPlatform(`index.${id}.title`),
          description: tPlatform(`index.${id}.description`),
        })).slice(0, MAX_SHORTCUTS)
      : []

  const firstMatch = visible[0]?.items[0]

  // Enter opens the first match, arrows walk the cards, Escape clears.
  const onSearchKey = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Escape') {
      setQuery('')
    } else if (event.key === 'Enter' && shortcuts[0]) {
      event.preventDefault()
      void navigate({
        to: PLATFORM_PAGE_PATH[shortcuts[0].page],
        hash: shortcuts[0].anchor,
      })
    } else if (event.key === 'Enter' && firstMatch) {
      event.preventDefault()
      void navigate({ to: firstMatch.to })
    } else if (event.key === 'ArrowDown') {
      event.preventDefault()
      focusables(listRef.current)[0]?.focus()
    }
  }

  const onListKey = (event: KeyboardEvent<HTMLDivElement>) => {
    const keys = ['ArrowDown', 'ArrowUp', 'ArrowRight', 'ArrowLeft']
    if (!keys.includes(event.key)) return
    const links = focusables(listRef.current)
    const at = links.indexOf(document.activeElement as HTMLElement)
    if (at < 0) return
    event.preventDefault()
    const step =
      event.key === 'ArrowDown' || event.key === 'ArrowRight' ? 1 : -1
    if (at + step < 0) inputRef.current?.focus()
    else links[Math.min(at + step, links.length - 1)]?.focus()
  }

  const searching = q.length >= 2 && settingHits.isLoading
  const searchFailed = q.length >= 2 && settingHits.isError

  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <PageBanner
        icon={<SettingsGlassIcon size="1.4em" />}
        titleKey="settings:nav.title"
        descriptionKey="settings:nav.description"
        size="compact"
        action={
          <div className="relative w-full sm:w-64">
            <SearchGlassIcon
              className="pointer-events-none absolute top-1/2 left-2.5 size-5 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              ref={inputRef}
              data-shortcut-search
              onKeyDown={onSearchKey}
              value={query}
              onChange={(event) => {
                setQuery(event.target.value)
              }}
              placeholder={t('nav.search')}
              aria-label={t('nav.search')}
              className="h-8 pl-9"
            />
          </div>
        }
      />

      {searching ? (
        <div
          role="status"
          aria-busy="true"
          aria-label={t('nav.searchLoading')}
          className="grid grid-cols-[repeat(auto-fill,minmax(17rem,1fr))] gap-3"
        >
          {Array.from({ length: 3 }, (_, i) => (
            <Skeleton key={i} className="h-20 w-full" />
          ))}
        </div>
      ) : null}

      {searchFailed ? (
        <EmptyState
          kind="error"
          icon={<TriangleAlertGlassIcon className="size-5" />}
          title={t('nav.searchFailedTitle')}
          description={t('nav.searchFailedDescription')}
          action={
            <Button
              size="sm"
              variant="outline"
              onClick={() => {
                void settingHits.refetch()
              }}
            >
              {t('nav.retry')}
            </Button>
          }
        />
      ) : null}

      {shortcuts.length > 0 ? (
        <ul
          aria-label={tPlatform('overview.search.results')}
          className="flex flex-wrap gap-2"
        >
          {shortcuts.map((entry) => (
            <li key={entry.id}>
              <Button
                size="sm"
                variant="outline"
                nativeButton={false}
                render={
                  <Link
                    to={PLATFORM_PAGE_PATH[entry.page]}
                    hash={entry.anchor}
                  />
                }
              >
                {tPlatform(`index.${entry.id}.title`)}
              </Button>
            </li>
          ))}
        </ul>
      ) : null}

      {visible.length === 0 && shortcuts.length === 0 ? (
        <EmptyState
          icon={<SearchGlassIcon className="size-6" />}
          title={t('nav.noMatchTitle', { query: query.trim() })}
          description={t('nav.noMatchDescription')}
        />
      ) : null}

      <div
        ref={listRef}
        onKeyDown={onListKey}
        className="flex flex-col gap-(--glinr-page-gap)"
      >
        {q.length > 0 ? (
          visible.map((section) => (
            <section key={section.id} className="space-y-1">
              <h2 className="px-2 text-sm font-medium text-foreground">
                {section.title}
              </h2>
              <div className="grid grid-cols-[repeat(auto-fill,minmax(17rem,1fr))] gap-x-3 gap-y-0.5">
                {section.items.map((item) => (
                  <SettingsItemLink key={item.to} item={item} detailed />
                ))}
              </div>
            </section>
          ))
        ) : (
          <>
            {recent.length > 0 ? (
              <nav
                aria-label={t('nav.recent')}
                className="flex flex-wrap items-center gap-1"
              >
                <span className="px-2 text-xs text-muted-foreground">
                  {t('nav.recent')}
                </span>
                {recent.map((item) => (
                  <SettingsItemLink
                    key={item.to}
                    item={item}
                    className="border border-border bg-card max-sm:nth-[n+4]:hidden"
                  />
                ))}
              </nav>
            ) : null}
            <div className="grid grid-cols-1 items-start gap-2 sm:grid-cols-2 sm:gap-3 lg:grid-cols-3 xl:grid-cols-4">
              {visible.map((section) => (
                <SettingsAreaCard
                  key={section.id}
                  section={section}
                  open={openArea === section.id}
                  onToggle={() => {
                    void navigate({
                      to: '/settings',
                      search:
                        openArea === section.id ? {} : { area: section.id },
                      replace: true,
                      resetScroll: false,
                    })
                  }}
                />
              ))}
            </div>
          </>
        )}
      </div>
    </div>
  )
}
