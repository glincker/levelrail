import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useApp } from '../../../queries/apps'
import { StorageAttachmentCard } from '../../../components/StorageAttachmentCard'
import { AppBucketsCard } from '../../../components/storageBuckets/AppBucketsCard'
import { LogDrainCard } from '../../../components/LogDrainCard'
import { DatabaseAttachmentCard } from '../../../components/DatabaseAttachmentCard'
import { DatabaseConnectionsCard } from '../../../components/DatabaseConnectionsCard'
import { CredentialBrokersPanel } from '../../../components/credentialBrokers/CredentialBrokersPanel'
import { AppIntegrationsCard } from '../../../components/AppIntegrationsCard'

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
      <AppIntegrationsCard appName={name} />
      <CredentialBrokersPanel appName={name} />
      <StorageAttachmentCard app={app} />
      <AppBucketsCard app={app} />
      <LogDrainCard app={app} />
      <DatabaseAttachmentCard app={app} />
      <DatabaseConnectionsCard app={app} />
      <Suspense fallback={null}>
        <AppModelsCard appName={name} />
        <AppEmailCard appName={name} />
      </Suspense>
    </div>
  )
}
