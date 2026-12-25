import { lazy, Suspense, useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { PlugGlassIcon, PlusGlassIcon, StoreGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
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
  const { data: plugins = [], isLoading, error } = usePlugins()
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
      <SettingsPage pageKey="settings-plugins">
        <div className="space-y-3">
          <SettingsPageIndex
            label={t('pluginsPage.sections.index', { ns: 'settingsSections' })}
          />
          {plugins.length > 0 ? (
            <Suspense fallback={null}>
              <PluginUpdatesCard />
            </Suspense>
          ) : null}
          <Suspense fallback={null}>
            <PluginProblemsCard />
          </Suspense>
          <SettingsSectionList>
            <SettingsSection
              id="installed"
              icon={<PlugGlassIcon size="1.4em" aria-hidden="true" />}
              title={t('tabs.installed')}
              summary={t('pluginsPage.sections.installedSummary', {
                ns: 'settingsSections',
                count: plugins.length,
              })}
              modified={plugins.length > 0 || Boolean(error)}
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
              keywords={plugins.map((p) => p.name).join(' ')}
            >
              <div className="space-y-4 p-4">
                {error ? (
                  <Alert variant="destructive">
                    <AlertTitle>{t('loadFailed')}</AlertTitle>
                    <AlertDescription>
                      {error.message} {t('loadFailedHint')}
                    </AlertDescription>
                  </Alert>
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
              summary={t('pluginsPage.sections.marketplaceSummary', {
                ns: 'settingsSections',
              })}
              keywords={t('pluginsPage.sections.marketplaceKeywords', {
                ns: 'settingsSections',
              })}
            >
              <div className="p-4">
                <MarketplaceTab />
              </div>
            </SettingsSection>
          </SettingsSectionList>
        </div>
      </SettingsPage>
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
