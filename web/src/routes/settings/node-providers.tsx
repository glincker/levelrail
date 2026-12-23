import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { CloudGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { ProviderPicker } from '../../components/nodeProviders/ProviderPicker'
import { TabPageHeader } from '@/components/ui/tab-page-header'
import { pickStringSearch } from '../../lib/urlDialog'
import { isProviderConnected } from '../../lib/providerConnectionState'
import {
  nodeProviderListQueryOptions,
  useNodeProviders,
} from '../../queries/nodeProvision'
import { PluginProviderTiles } from '../../components/nodeProviders/PluginProviderTiles'
import { NodeProviderCredentialsCard } from '../../components/NodeProviderCredentialsCard'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '../../components/settings/SettingsSkeletons'

// Instance-level, not scoped to one app: lives under routes/settings/
// next to registry-credentials.tsx and backup-targets.tsx, the same
// "credential used by name/kind from elsewhere" reasoning those files'
// own header comments give. Reachable directly here and via a link from
// the Nodes page's own Add node wizard when a provider has no stored
// token yet.
export const Route = createFileRoute('/settings/node-providers')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { connect?: string; method?: string } =>
    pickStringSearch(search, ['connect', 'method']),
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(nodeProviderListQueryOptions()),
  component: NodeProvidersSettingsPage,
  pendingComponent: NodeProvidersSettingsSkeleton,
})

// A fixed approximation of the real providers.map grid, matching
// OAuthSettingsSkeleton's own comment for the same reasoning.
function NodeProvidersSettingsSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton icon />
      <div className="grid gap-4 sm:grid-cols-2">
        <SettingsCardSkeleton description={false} rows={1} />
        <SettingsCardSkeleton description={false} rows={1} />
      </div>
    </div>
  )
}

function NodeProvidersSettingsPage() {
  const { t } = useTranslation('settings')
  const navigate = useNavigate()
  const providers = useNodeProviders().data
  const connect = (provider: string) => {
    void navigate({
      to: '/settings/node-providers',
      search: { connect: provider },
    })
  }
  const noneConnected = providers ? !providers.some(isProviderConnected) : false

  return (
    <PageTemplate
      title={t('nodeProvidersPage.title')}
      banner={
        <TabPageHeader
          icon={<CloudGlassIcon size="1.4em" />}
          title={t('nodeProvidersPage.title')}
          description={t('nodeProvidersPage.description')}
          actions={
            <ProviderPicker
              providers={providers}
              label={t('nodeProvidersPage.connectCloud')}
              variant={providers && !noneConnected ? 'default' : 'outline'}
              onPick={connect}
            />
          }
        />
      }
    >
      <div className="@container mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
        <NodeProviderCredentialsCard onConnect={connect} />
        <PluginProviderTiles />
      </div>
    </PageTemplate>
  )
}
