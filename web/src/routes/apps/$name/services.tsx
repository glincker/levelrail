import { useTranslation } from 'react-i18next'
import { Suspense, lazy } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { LayersGlassIcon, RocketGlassIcon } from '@thesvg/ui-react'
import { appGroupQueryOptions, useAppGroup } from '../../../queries/appGroup'
import { AppServicesPanel } from '../../../components/AppServicesPanel'
import { AppProcessesCard } from '../../../components/AppProcessesCard'
import { AppQueuesCard } from '../../../components/queues/AppQueuesCard'
import { PROCESSES_ID } from '../../../components/queues/processesId'
import { ComposeStackPanel } from '../../../components/ComposeStackPanel'
import { DeploySpecForm } from '../../../components/DeploySpecForm'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { Skeleton } from '@/components/ui/skeleton'

const RuntimeOptionsPanel = lazy(
  () => import('../../../components/apps/RuntimeOptionsCard'),
)

const CleanStopCard = lazy(
  () => import('../../../components/apps/CleanStopCard'),
)

// Lazy: only compose apps render it, so it stays out of first load.
const ComposeSourceCard = lazy(
  () => import('../../../components/ComposeSourceCard'),
)

const ComposeUploadCard = lazy(
  () => import('../../../components/apps/ComposeUploadCard'),
)

const GitPushRemoteCard = lazy(() =>
  import('../../../components/GitPushRemoteCard').then((m) => ({
    default: m.GitPushRemoteCard,
  })),
)

const ComposeProfilesCard = lazy(() =>
  import('../../../components/ComposeProfilesCard').then((m) => ({
    default: m.ComposeProfilesCard,
  })),
)

// Safe to visit for a single-service app too, see AppServicesPanel's own comment.
export const Route = createFileRoute('/apps/$name/services')({
  loader: ({ context: { queryClient }, params: { name } }) =>
    queryClient.ensureQueryData(appGroupQueryOptions(name)),
  component: ServicesSection,
  pendingComponent: ServicesSectionSkeleton,
})

function ServicesSection() {
  const { name } = Route.useParams()
  const { data: group } = useAppGroup(name)

  return (
    <div className="space-y-6">
      <ComposeStackPanel appId={group.app_id} />
      {group.app_id ? (
        <Suspense fallback={null}>
          <ComposeSourceCard appName={group.app_id} />
          <ComposeProfilesCard appName={group.app_id} />
          <ComposeUploadCard appName={group.app_id} />
          <GitPushRemoteCard appName={group.app_id} />
        </Suspense>
      ) : null}
      <AppServicesPanel appName={name} />
      <AppQueuesCard appName={name} />
      <div id={PROCESSES_ID} tabIndex={-1} className="empty:hidden">
        <AppProcessesCard appName={name} />
      </div>
      <DeploySpecForm appName={name} />
      <Suspense fallback={null}>
        <CleanStopCard appName={name} />
        <RuntimeOptionsPanel
          appName={name}
          services={serviceKeys(name, group.services)}
        />
      </Suspense>
    </div>
  )
}

// The API addresses a compose member by its service key, the app itself by its name.
function serviceKeys(app: string, services: { name: string }[]): string[] {
  return services.map((s) =>
    s.name === app
      ? app
      : s.name.startsWith(`${app}-`)
        ? s.name.slice(app.length + 1)
        : s.name,
  )
}

// Mirrors AppServicesPanel's card+table and DeploySpecForm's card+form
// below it, the two cards this route actually renders.
function ServicesSectionSkeleton() {
  const { t } = useTranslation('appServices')
  return (
    <div className="space-y-6" aria-hidden="true">
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <LayersGlassIcon className="size-5" /> {t('skeleton.title')}{' '}
          </CardTitle>
          <Skeleton className="h-4 w-64" />
        </CardHeader>
        <CardContent className="space-y-3">
          <Skeleton className="h-5 w-32" />
          <TableSkeleton columnCount={5} rowCount={3} />
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <RocketGlassIcon className="size-5" />
            {t('skeleton.deploy')}{' '}
          </CardTitle>
          <Skeleton className="h-4 w-72" />
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex flex-col gap-3 sm:flex-row">
            <Skeleton className="h-9 flex-[2]" />
            <Skeleton className="h-9 flex-1" />
            <Skeleton className="h-9 flex-1" />
          </div>
          <Skeleton className="h-16 w-full rounded-md" />
          <div className="flex flex-wrap items-center justify-between">
            <Skeleton className="h-8 w-28 rounded-md" />
            <Skeleton className="h-8 w-32 rounded-md" />
          </div>
        </CardContent>
      </Card>
    </div>
  )
}
