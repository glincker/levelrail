import { useDeferredValue, useState } from 'react'
import { useInfiniteQuery } from '@tanstack/react-query'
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
import { useStandaloneDomains } from '../../queries/standaloneDomains'
import { ExternalLaunchTile } from './ExternalLaunchTile'
import { NewAppMenu } from '../NewAppMenu'
import { LaunchTile } from './LaunchTile'

export function LaunchPage() {
  const { t } = useTranslation('launch')
  useEnvironmentScope()
  const [query, setQuery] = useState('')
  const q = useDeferredValue(query.trim())
  const {
    data,
    isPending,
    isError,
    hasNextPage,
    isFetchingNextPage,
    fetchNextPage,
  } = useInfiniteQuery(appPagesQueryOptions({ q }))
  const apps = data?.pages.flatMap((p) => p.items) ?? []
  const external = (useExternalApps().data ?? []).filter((a) =>
    a.name.toLowerCase().includes(q.toLowerCase()),
  )
  const domains = useStandaloneDomains().data ?? []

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
        <p role="alert" className="text-sm text-destructive">
          {t('loadFailed')}
        </p>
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
        <ul className="grid grid-cols-1 gap-2 @2xl:grid-cols-2 @5xl:grid-cols-3">
          {apps.map((app) => (
            <LaunchTile key={app.name} app={app} />
          ))}
          {external.map((app) => (
            <ExternalLaunchTile
              key={`external:${app.name}`}
              app={app}
              domains={domains}
            />
          ))}
        </ul>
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
