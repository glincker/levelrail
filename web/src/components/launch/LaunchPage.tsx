import { LoadError } from '@/components/LoadError'
import { lazy, Suspense, useDeferredValue, useId, useState } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { LayoutGridGlassIcon } from '@thesvg/ui-react'
import { SkeletonList } from '@/components/kit'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { useEnvironmentScope } from '../../lib/environmentScope'
import { appPagesQueryOptions } from '../../queries/appPages'
import { useExternalApps } from '../../queries/externalApps'
import { projectListQueryOptions } from '../../queries/projects'
import { useStandaloneDomains } from '../../queries/standaloneDomains'
import { ExternalLaunchTile } from './ExternalLaunchTile'
import { NewAppMenu } from '../NewAppMenu'
import { LaunchTile } from './LaunchTile'
import {
  arrange,
  DEFAULT_LAYOUT,
  groupByProject,
  moveTile,
  toggleHidden,
  useLaunchLayout,
} from './launchLayout'
import type { AppListEntry } from '../../types/appDetail'
import type { ExternalApp } from '../../queries/externalApps'

const TileControls = lazy(() => import('./TileControls'))

type Tile = { id: string; name: string; projectId: string } & (
  | { app: AppListEntry; external?: undefined }
  | { app?: undefined; external: ExternalApp }
)

export function LaunchPage() {
  const { t } = useTranslation('launch')
  useEnvironmentScope()
  const [query, setQuery] = useState('')
  const q = useDeferredValue(query.trim())
  const {
    data,
    isPending,
    isError,
    error,
    refetch,
    hasNextPage,
    isFetchingNextPage,
    fetchNextPage,
  } = useInfiniteQuery(appPagesQueryOptions({ q }))
  const apps = data?.pages.flatMap((p) => p.items) ?? []
  const external = (useExternalApps().data ?? []).filter((a) =>
    a.name.toLowerCase().includes(q.toLowerCase()),
  )
  const domains = useStandaloneDomains().data ?? []
  const headingId = useId()
  const [layout, setLayout] = useLaunchLayout()
  const [arranging, setArranging] = useState(false)
  const [moved, setMoved] = useState('')
  const projects = useQuery({
    ...projectListQueryOptions(),
    enabled: layout.grouped,
    retry: false,
  })

  const tiles = arrange<Tile>(
    [
      ...apps.map((app) => ({
        id: `app:${app.name}`,
        name: app.name,
        projectId: app.project_id ?? '',
        app,
      })),
      ...external.map((app) => ({
        id: `external:${app.name}`,
        name: app.name,
        projectId: '',
        external: app,
      })),
    ],
    layout.order,
  )
  const hidden = new Set(layout.hidden)
  // A search still finds a hidden app, so hiding never loses one.
  const shown =
    arranging || q !== '' ? tiles : tiles.filter((x) => !hidden.has(x.id))
  const names = new Map(projects.data?.map((p) => [p.id, p.name]))
  const grouped = layout.grouped && projects.data !== undefined
  const groups = grouped
    ? groupByProject(shown, names)
    : [{ projectId: '', tiles: shown }]
  const groupName = (id: string) =>
    id === '' ? t('noProject') : (names.get(id) ?? t('otherProject'))

  const renderTile = (tile: Tile, index: number, group: readonly Tile[]) => {
    const isHidden = hidden.has(tile.id)
    const controls = arranging ? (
      <Suspense fallback={null}>
        <TileControls
          name={tile.name}
          hidden={isHidden}
          canMoveBack={index > 0}
          canMoveForward={index < group.length - 1}
          onMove={(delta) => {
            setLayout(
              moveTile(
                layout,
                tiles.map((x) => x.id),
                group.map((x) => x.id),
                tile.id,
                delta,
              ),
            )
            setMoved(
              t('moved', {
                name: tile.name,
                position: index + delta + 1,
                total: group.length,
              }),
            )
          }}
          onToggleHidden={() => {
            setLayout(toggleHidden(layout, tile.id))
          }}
        />
      </Suspense>
    ) : undefined
    return tile.app ? (
      <LaunchTile
        key={tile.id}
        app={tile.app}
        hidden={isHidden}
        controls={controls}
      />
    ) : (
      <ExternalLaunchTile
        key={tile.id}
        app={tile.external}
        domains={domains}
        hidden={isHidden}
        controls={controls}
      />
    )
  }

  return (
    <PageTemplate
      icon={<LayoutGridGlassIcon size="1.4em" />}
      title={t('title')}
      description={t('description')}
      width="wide"
      actions={
        <Input
          type="search"
          value={query}
          onChange={(e) => {
            setQuery(e.target.value)
          }}
          placeholder={t('search')}
          aria-label={t('search')}
          className="h-10 w-full sm:w-56"
        />
      }
    >
      {isPending ? (
        <SkeletonList rows={4} />
      ) : isError && apps.length === 0 ? (
        <LoadError
          title={t('loadFailed')}
          error={error}
          onRetry={() => void refetch()}
        />
      ) : apps.length === 0 && external.length === 0 ? (
        q === '' ? (
          <EmptyState
            className="gap-2 border-0 bg-transparent py-4"
            icon={<LayoutGridGlassIcon className="size-6" />}
            title={t('emptyTitle')}
            description={t('emptyBody')}
            action={<NewAppMenu />}
          />
        ) : (
          <p className="text-sm text-muted-foreground">{t('noMatch')}</p>
        )
      ) : (
        <div className="flex flex-col gap-4">
          <div className="flex flex-wrap items-center gap-2">
            <Button
              variant={layout.grouped ? 'secondary' : 'outline'}
              size="sm"
              aria-pressed={layout.grouped}
              onClick={() => {
                setLayout({ ...layout, grouped: !layout.grouped })
              }}
            >
              {t('group')}
            </Button>
            <Button
              variant={arranging ? 'default' : 'outline'}
              size="sm"
              onClick={() => {
                setArranging(!arranging)
                setMoved('')
              }}
            >
              {arranging ? t('done') : t('arrange')}
            </Button>
            {arranging ? (
              <>
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={
                    layout.order.length === 0 && layout.hidden.length === 0
                  }
                  onClick={() => {
                    setLayout({ ...DEFAULT_LAYOUT, grouped: layout.grouped })
                  }}
                >
                  {t('reset')}
                </Button>
                <p className="text-xs text-muted-foreground">
                  {t('arrangeHint')}
                </p>
              </>
            ) : null}
            <span role="status" className="sr-only">
              {moved}
            </span>
          </div>
          {layout.grouped && projects.isError ? (
            <LoadError
              title={t('groupFailed')}
              error={projects.error}
              onRetry={() => void projects.refetch()}
            />
          ) : null}
          {shown.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t('allHidden')}</p>
          ) : null}
          {groups.map((group) => {
            const id = `${headingId}-${group.projectId}`
            return (
              <section
                key={group.projectId}
                aria-labelledby={grouped ? id : undefined}
                className="flex flex-col gap-2"
              >
                {grouped ? (
                  <h2
                    id={id}
                    className="text-sm font-medium wrap-anywhere text-foreground"
                  >
                    {groupName(group.projectId)}
                  </h2>
                ) : null}
                <ul className="grid grid-cols-1 gap-2 @2xl:grid-cols-2 @5xl:grid-cols-3">
                  {group.tiles.map(renderTile)}
                </ul>
              </section>
            )
          })}
        </div>
      )}
      {hasNextPage ? (
        <Button
          variant="outline"
          disabled={isFetchingNextPage}
          onClick={() => {
            void fetchNextPage()
          }}
        >
          {t('more')}
        </Button>
      ) : null}
    </PageTemplate>
  )
}

// ref: 0607df2ef449
