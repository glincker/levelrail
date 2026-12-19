import { createFileRoute, useNavigate } from '@tanstack/react-router'
import { CloudGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Button } from '@/components/ui/button'
import { TabPageHeader } from '@/components/ui/tab-page-header'
import { pickStringSearch } from '../../lib/urlDialog'
import { isProviderConnected } from '../../lib/providerConnectionState'
import {
  nodeProviderListQueryOptions,
  useNodeProviders,
} from '../../queries/nodeProvision'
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
  // The header action opens the first provider still missing a credential.
  const connect = (provider?: string) => {
    const target =
      provider ??
      providers?.find((p) => !isProviderConnected(p) && p.provider !== 'custom')
        ?.provider ??
      providers?.[0]?.provider
    if (target) void navigate({ to: '.', search: { connect: target } as never })
  }

  return (
    <PageTemplate title={t('nodeProvidersPage.title')}>
      <div className="@container mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
        <TabPageHeader
          icon={<CloudGlassIcon size="1.4em" />}
          title={t('nodeProvidersPage.title')}
          description={t('nodeProvidersPage.description')}
          actions={
            <Button
              size="sm"
              aria-haspopup="dialog"
              onClick={() => {
                connect()
              }}
            >
              <PlusGlassIcon size="1.4em" aria-hidden="true" />
              {t('nodeProvidersPage.connectCloud')}
            </Button>
          }
        />
        <NodeProviderCredentialsCard onConnect={connect} />
      </div>
    </PageTemplate>
  )
}
