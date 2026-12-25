import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useApp } from '../../../queries/apps'
import { StorageAttachmentCard } from '../../../components/StorageAttachmentCard'
import { AppBucketsCard } from '../../../components/storageBuckets/AppBucketsCard'
import { DatabaseAttachmentCard } from '../../../components/DatabaseAttachmentCard'
import { DatabaseConnectionsCard } from '../../../components/DatabaseConnectionsCard'
import { CredentialBrokersPanel } from '../../../components/credentialBrokers/CredentialBrokersPanel'
import { AppIntegrationsCard } from '../../../components/AppIntegrationsCard'
import { Skeleton } from '@/components/ui/skeleton'

const LogDrainCard = lazy(() =>
  import('../../../components/LogDrainCard').then((m) => ({
    default: m.LogDrainCard,
  })),
)

const AppTrackingCard = lazy(() =>
  import('../../../components/errorTracking/AppTrackingCard').then((m) => ({
    default: m.AppTrackingCard,
  })),
)

const MissedLogs = lazy(() =>
  import('../../../components/logDrainResend/MissedLogs').then((m) => ({
    default: m.MissedLogs,
  })),
)

// Below the fold, split out so the tab chunk stays within its budget.
const AppModelsCard = lazy(() =>
  import('../../../components/AppModelsCard').then((m) => ({
    default: m.AppModelsCard,
  })),
)
const AppEmailCard = lazy(() =>
  import('../../../components/AppEmailCard').then((m) => ({
    default: m.AppEmailCard,
  })),
)

// Former Overview-page cards (bucket/log-sink/database attachment)
// plus the curated third-party tool catalog (AppIntegrationsCard):
// everything here attaches something to this app, either an external
// resource or a catalog add-on.
export const Route = createFileRoute('/apps/$name/integrations')({
  component: IntegrationsSection,
})

function IntegrationsSection() {
  const { name } = Route.useParams()
  const { data: app } = useApp(name)

  return (
    <div className="space-y-6">
      <Suspense fallback={<Skeleton className="h-40 w-full" />}>
        <AppTrackingCard appName={name} />
      </Suspense>
      <AppIntegrationsCard appName={name} />
      <CredentialBrokersPanel appName={name} />
      <StorageAttachmentCard app={app} />
      <AppBucketsCard app={app} />
      <Suspense fallback={<Skeleton className="h-40 w-full" />}>
        <LogDrainCard app={app} />
      </Suspense>
      {app.log_drain?.enabled ? (
        <Suspense fallback={null}>
          <MissedLogs appName={name} />
        </Suspense>
      ) : null}
      <DatabaseAttachmentCard app={app} />
      <DatabaseConnectionsCard app={app} />
      <Suspense fallback={null}>
        <AppModelsCard appName={name} />
        <AppEmailCard appName={name} />
      </Suspense>
    </div>
  )
}
