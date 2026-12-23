import { useId, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { createFileRoute, Link, useNavigate } from '@tanstack/react-router'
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
  type LabelledSettingsItem,
} from '../../hooks/useSettingsNav'
import { useSearch } from '../../queries/search'
import {
  filterPlatformSettings,
  PLATFORM_PAGE_PATH,
} from '../../lib/platformSettingsIndex'
import { Badge } from '@/components/ui/badge'
import { BETA_FEATURES_PATH, lockedSearch } from '../../lib/experimental'
import { PageBanner } from '../../components/PageBanner'
import { EmptyState } from '../../components/ui/empty-state'
import { Button } from '../../components/ui/button'
import { Input } from '../../components/ui/input'
import { Skeleton } from '../../components/ui/skeleton'
import {
  Card,
  CardHeader,
  CardTitle,
  CardDescription,
} from '../../components/ui/card'
import { ClipReveal } from '@/components/ui/ClipReveal'

const MAX_SHORTCUTS = 3

export const Route = createFileRoute('/settings/')({
  component: SettingsHubPage,
})

// Focus ring sits on the link so it follows the card radius.
const HUB_LINK =
  'block rounded-(--glinr-radius-card) outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background'

function HubCardLink({ item }: { item: LabelledSettingsItem }) {
  const { t } = useTranslation()
  const card = (
    <Card interactive className="h-full p-0">
      <CardHeader className="gap-1 p-3">
        <CardTitle className="flex items-center gap-2 text-sm font-medium">
          <item.icon className="size-5" />
          {item.title}
          {item.locked ? (
            <Badge variant="muted">{t('shell.locked.badge')}</Badge>
          ) : null}
        </CardTitle>
        <CardDescription className="line-clamp-2 text-xs">
          {item.description}
        </CardDescription>
      </CardHeader>
    </Card>
  )
  if (item.locked && item.feature) {
    return (
      <Link
        to={BETA_FEATURES_PATH}
        search={lockedSearch(item.feature)}
        className={HUB_LINK}
        data-locked="true"
      >
        {card}
      </Link>
    )
  }
  return (
    <Link to={item.to} className={HUB_LINK}>
      {card}
    </Link>
  )
}

// Sections after the first two are plain link lists: same destinations, a fraction of the height.
function CompactHubLink({ item }: { item: LabelledSettingsItem }) {
  const { t } = useTranslation()
  const locked = item.locked && item.feature
  const descId = useId()
  return (
    <Link
      to={locked ? BETA_FEATURES_PATH : item.to}
      search={locked && item.feature ? lockedSearch(item.feature) : undefined}
      title={item.description}
      aria-describedby={descId}
      className="flex h-8 min-w-0 items-center gap-2 rounded-md px-2 text-sm text-foreground outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring"
    >
      <item.icon className="size-4 shrink-0 text-muted-foreground" />
      <span className="truncate">
        <ClipReveal text={item.title} />
        {item.title}
      </span>
      <span id={descId} className="sr-only">
        {item.description}
      </span>
      {locked ? <Badge variant="muted">{t('shell.locked.badge')}</Badge> : null}
    </Link>
  )
}

function SettingsHubPage() {
  const { t } = useTranslation('settings')
  const navigate = useNavigate()
  const inputRef = useRef<HTMLInputElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  const sections = useSettingsNav()
  const [query, setQuery] = useState('')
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
      listRef.current?.querySelector<HTMLAnchorElement>('a')?.focus()
    }
  }

  const onListKey = (event: KeyboardEvent<HTMLDivElement>) => {
    const keys = ['ArrowDown', 'ArrowUp', 'ArrowRight', 'ArrowLeft']
    if (!keys.includes(event.key)) return
    const links = Array.from(
      listRef.current?.querySelectorAll<HTMLAnchorElement>('a') ?? [],
    )
    const at = links.indexOf(document.activeElement as HTMLAnchorElement)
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
        {visible.map((section, index) => (
          <section
            key={section.id}
            id={`settings-${section.id}`}
            className="scroll-mt-20 space-y-2 pt-3"
          >
            <div className="flex items-baseline justify-between gap-3">
              <div>
                <h2 className="text-sm font-medium text-foreground">
                  {section.title}
                </h2>
                <p className="text-xs text-muted-foreground">
                  {section.description}
                </p>
              </div>
              <span className="text-xs text-muted-foreground tabular-nums">
                {section.items.length}
              </span>
            </div>
            {index < 2 || q.length > 0 ? (
              <div className="grid grid-cols-[repeat(auto-fill,minmax(17rem,1fr))] gap-3">
                {section.items.map((item) => (
                  <HubCardLink key={item.to} item={item} />
                ))}
              </div>
            ) : (
              <div className="grid grid-cols-[repeat(auto-fill,minmax(13rem,1fr))] gap-x-3 gap-y-0.5">
                {section.items.map((item) => (
                  <CompactHubLink key={item.to} item={item} />
                ))}
              </div>
            )}
          </section>
        ))}
      </div>
    </div>
  )
}
