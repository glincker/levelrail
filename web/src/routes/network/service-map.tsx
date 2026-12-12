import { lazy, Suspense } from 'react'
import { createFileRoute, Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GraphHubGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { buttonVariants } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { PageBanner } from '../../components/PageBanner'
import { ServiceMapTable } from '../../components/network/ServiceMapTable'
import { routeErrorMessage } from '../../lib/apiError'
import { useServiceMap } from '../../queries/serviceMap'
import {
  parseServiceMapSearch,
  SERVICE_MAP_WINDOWS,
} from '../../types/serviceMap'

const ServiceMapGraph = lazy(
  () => import('../../components/network/ServiceMapGraph'),
)

export const Route = createFileRoute('/network/service-map')({
  validateSearch: parseServiceMapSearch,
  component: ServiceMapPage,
})

function ServiceMapPage() {
  const { t } = useTranslation('network')
  const window = Route.useSearch().window ?? '1h'
  const map = useServiceMap(window)

  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <PageBanner
        icon={<GraphHubGlassIcon size="1.4em" />}
        titleKey="network:serviceMap.title"
        descriptionKey="network:serviceMap.description"
        size="compact"
      />
      <nav aria-label={t('serviceMap.window')} className="flex flex-wrap gap-2">
        {SERVICE_MAP_WINDOWS.map((w) => (
          <Link
            key={w}
            to="/network/service-map"
            search={w === '1h' ? {} : { window: w }}
            aria-current={w === window ? 'true' : undefined}
            className={buttonVariants({
              variant: w === window ? 'default' : 'outline',
              size: 'sm',
            })}
          >
            {w}
          </Link>
        ))}
      </nav>
      {map.error ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('serviceMap.loadError')} {routeErrorMessage(map.error)}
          </AlertDescription>
        </Alert>
      ) : !map.data ? (
        <Skeleton className="h-64 w-full" />
      ) : (
        <>
          {map.data.edges.length > 0 ? (
            <Suspense fallback={<Skeleton className="h-48 w-full" />}>
              <ServiceMapGraph map={map.data} />
            </Suspense>
          ) : null}
          <ServiceMapTable map={map.data} />
        </>
      )}
    </div>
  )
}

// ref: b8060ec4ac09
