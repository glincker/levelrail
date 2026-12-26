import { lazy, Suspense, useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PlugGlassIcon, PlusGlassIcon, StoreGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { LoadError } from '@/components/LoadError'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { SettingsPanelGrid } from '../../components/settingsKit/settingsPage'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import { ApprovalDialog } from '../../components/plugins/ApprovalDialog'
import { EgressBanner } from '../../components/plugins/EgressBanner'
import { InstallPluginDialog } from '../../components/plugins/InstallPluginDialog'
import { PanelHost } from '../../components/plugins/PanelHost'
import { MarketplaceTab } from '../../components/plugins/MarketplaceTab'
import { PluginPanels } from '../../components/plugins/PluginPanels'
import { PluginTable } from '../../components/plugins/PluginTable'
import { TrustedKeysCard } from '../../components/plugins/TrustedKeysCard'
import { requireExperimental } from '../../lib/experimental'
import {
  pluginKeysQueryOptions,
  pluginsQueryOptions,
  usePlugins,
  type Plugin,
} from '../../queries/plugins'

const PluginUpdatesCard = lazy(() =>
  import('../../components/plugins/PluginUpdatesCard').then((m) => ({
    default: m.PluginUpdatesCard,
  })),
)

const PluginProblemsCard = lazy(
  () => import('../../components/plugins/PluginProblemsCard'),
)

export const Route = createFileRoute('/settings/plugins')({
  beforeLoad: ({ context: { queryClient }, location }) =>
    requireExperimental(queryClient, 'plugins', location.href),
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(pluginsQueryOptions()),
      queryClient.ensureQueryData(pluginKeysQueryOptions()),
    ]),
  component: PluginsPage,
  pendingComponent: () => <TableSkeleton columnCount={5} rowCount={3} />,
})

function PluginsPage() {
  const { t } = useTranslation(['plugins', 'settingsSections'])
  const { data: plugins = [], isLoading, error, refetch } = usePlugins()
  const [installing, setInstalling] = useState(false)
  const [reviewing, setReviewing] = useState<Plugin | null>(null)
  const [upgrading, setUpgrading] = useState<Plugin | null>(null)
  // The hash opens the collapsed keys section and scrolls to it.
  const showKeys = () => {
    window.location.hash = 'plugin-trusted-keys'
  }
  const needsReview = plugins.filter((p) => p.approved_at === '').length

  return (
    <PageTemplate
      icon={<PlugGlassIcon size="1.4em" />}
      title={t('title')}
      description={t('description')}
      helpPath="/plugins"
      actions={
        <Button type="button" onClick={() => setInstalling(true)}>
          <PlusGlassIcon size="1.4em" aria-hidden="true" />
          {t('install')}
        </Button>
      }
    >
      <div className="space-y-3">
        {plugins.length > 0 ? (
          <Suspense fallback={null}>
            <PluginUpdatesCard />
          </Suspense>
        ) : null}
        <Suspense fallback={null}>
          <PluginProblemsCard />
        </Suspense>
        <SettingsPanelGrid>
          <SettingsSection
            id="installed"
            className="@4xl:col-span-2"
            icon={<PlugGlassIcon size="1.4em" aria-hidden="true" />}
            title={t('tabs.installed')}
            description={t('pluginsPage.sections.installedSummary', {
              ns: 'settingsSections',
              count: plugins.length,
            })}
            attention={
              needsReview > 0
                ? {
                    label: t('pluginsPage.sections.needsReview', {
                      ns: 'settingsSections',
                      count: needsReview,
                    }),
                  }
                : undefined
            }
          >
            <div className="space-y-4 p-4">
              {error ? (
                <LoadError
                  title={t('loadFailed')}
                  error={error}
                  onRetry={() => void refetch()}
                />
              ) : isLoading ? (
                <TableSkeleton columnCount={5} rowCount={3} />
              ) : plugins.length === 0 ? (
                <EmptyState
                  className="gap-2 border-0 bg-transparent py-4"
                  icon={<PlugGlassIcon className="size-6" />}
                  title={t('empty.title')}
                  description={t('empty.description')}
                  action={
                    <Button type="button" onClick={() => setInstalling(true)}>
                      {t('install')}
                    </Button>
                  }
                />
              ) : (
                <>
                  <EgressBanner plugins={plugins} />
                  <PluginTable
                    plugins={plugins}
                    onReview={setReviewing}
                    onUpgrade={setUpgrading}
                    onTrustKeys={showKeys}
                  />
                </>
              )}
              <PanelHost slot="plugins" />
            </div>
          </SettingsSection>
          <PluginPanels plugins={plugins} />
          <TrustedKeysCard />
          <SettingsSection
            id="marketplace"
            icon={<StoreGlassIcon size="1.4em" aria-hidden="true" />}
            title={t('tabs.marketplace')}
            className="@4xl:col-span-2"
            description={t('pluginsPage.sections.marketplaceSummary', {
              ns: 'settingsSections',
            })}
          >
            <div className="p-4">
              <MarketplaceTab />
            </div>
          </SettingsSection>
        </SettingsPanelGrid>
      </div>
      <InstallPluginDialog
        open={installing}
        onClose={() => setInstalling(false)}
        onInstalled={(plugin) => {
          setInstalling(false)
          if (plugin.approved_at === '') setReviewing(plugin)
        }}
      />
      <InstallPluginDialog
        key={upgrading?.name ?? 'none'}
        open={upgrading !== null}
        upgradeOf={upgrading?.name}
        onClose={() => setUpgrading(null)}
        onInstalled={(plugin) => {
          setUpgrading(null)
          if (plugin.approved_at === '') setReviewing(plugin)
        }}
      />
      <ApprovalDialog plugin={reviewing} onClose={() => setReviewing(null)} />
    </PageTemplate>
  )
}
