import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useSuspenseQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { registryCredentialListQueryOptions } from '../../queries/registryCredentials'
import { RegistryCredentialTable } from '../../components/RegistryCredentialTable'
import { CreateRegistryCredentialDialog } from '../../components/CreateRegistryCredentialDialog'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Badge } from '@/components/ui/badge'
import { Banner } from '@/components/ui/banner'
import { pickStringSearch } from '../../lib/urlDialog'
import { RegistryVendorGrid } from '../../components/registry/RegistryVendorGrid'
import { BuiltInRegistryCard } from '../../components/registry/BuiltInRegistryCard'
import { PackageRegistriesCard } from '../../components/registry/PackageRegistriesCard'
import { useRegistryStatus } from '../../queries/registry'
import { usePackageRegistries } from '../../queries/registryVendors'
import { showRegistryExtras } from '../../lib/settingsPageState'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { SettingsPageTitle } from '../../components/settings/SettingsPageTitle'

const CloudRegistryCards = lazy(
  () => import('../../components/registry/CloudRegistryCards'),
)

const DockerHubConnectionCard = lazy(
  () => import('../../components/registry/DockerHubConnectionCard'),
)

const ImageMirrorCard = lazy(() =>
  import('../../components/ImageMirrorCard').then((m) => ({
    default: m.ImageMirrorCard,
  })),
)

// Account-level, same reasoning settings/backup-targets.tsx's own doc
// comment gives: a registry credential isn't scoped to one app, it's
// referenced by name from any app.yaml's build.registryCredential
// field, so it lives here rather than under routes/apps/.
export const Route = createFileRoute('/settings/registry-credentials')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { connect?: string; ecosystem?: string } =>
    pickStringSearch(search, ['connect', 'ecosystem']),
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(registryCredentialListQueryOptions()),
  component: RegistryCredentialsPage,
  pendingComponent: RegistryCredentialsPending,
})

function RegistryCredentialsPage() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const { data: credentials } = useSuspenseQuery(
    registryCredentialListQueryOptions(),
  )
  const builtIn = useRegistryStatus()
  const packages = usePackageRegistries()
  const extras = showRegistryExtras({
    loading: builtIn.isLoading || packages.isLoading,
    credentialCount: credentials.length,
    builtInEnabled: builtIn.data?.enabled ?? false,
    packageRegistryCount: packages.data?.length ?? 0,
  })
  const attentionCount = credentials.filter(
    (c) => c.expiry_status === 'expired' || c.expiry_status === 'expiring_soon',
  ).length
  const expired = credentials.filter((c) => c.expiry_status === 'expired')
  const expiring = credentials.filter(
    (c) => c.expiry_status === 'expiring_soon',
  )

  let banner = null
  if (expired.length > 0) {
    banner = (
      <Banner
        variant="critical"
        title={t('registryPage.banner.expired', { count: expired.length })}
      >
        {t('registryPage.banner.expiredBody')}
      </Banner>
    )
  } else if (expiring.length > 0) {
    banner = (
      <Banner
        variant="warning"
        title={t('registryPage.banner.expiring', { count: expiring.length })}
      >
        {t('registryPage.banner.expiringBody')}
      </Banner>
    )
  }

  return (
    <PageTemplate
      icon={<KeyGlassIcon size="1.4em" />}
      eyebrow={t('registryPage.eyebrow')}
      title={t('registryPage.title')}
      description={t('registryPage.description')}
      helpPath="/templates-and-registry"
      helpLabel={t('registryPage.help')}
      status={
        <Badge variant={credentials.length > 0 ? 'success' : 'muted'}>
          {t('registryPage.count', { count: credentials.length })}
        </Badge>
      }
      actions={<CreateRegistryCredentialDialog />}
      banners={banner}
    >
      <SettingsPage pageKey="settings-registry-credentials">
        <div className="space-y-3">
          <SettingsPageIndex
            label={t('registriesPage.sections.pageIndex', {
              ns: 'settingsSections',
            })}
          />
          <SettingsSectionList>
            {extras ? <BuiltInRegistryCard /> : null}
            <SettingsSection
              id="saved-logins"
              icon={<KeyGlassIcon className="size-5" />}
              title={t('registriesPage.sections.logins.title', {
                ns: 'settingsSections',
              })}
              description={t('registriesPage.sections.logins.description', {
                ns: 'settingsSections',
              })}
              summary={t('registriesPage.sections.logins.summary', {
                ns: 'settingsSections',
                count: credentials.length,
              })}
              keywords="docker ghcr ecr gcr acr docker hub login credentials pull private images vendors"
              attention={
                attentionCount > 0
                  ? {
                      label: t('registriesPage.sections.logins.attention', {
                        ns: 'settingsSections',
                        count: attentionCount,
                      }),
                    }
                  : undefined
              }
              modified={credentials.length === 0}
            >
              <div className="space-y-6 p-4">
                <Suspense fallback={null}>
                  <CloudRegistryCards credentials={credentials} />
                </Suspense>
                <Suspense fallback={null}>
                  <DockerHubConnectionCard credentials={credentials} />
                </Suspense>
                <RegistryCredentialTable credentials={credentials} />
                <RegistryVendorGrid />
              </div>
            </SettingsSection>
            <SettingsSection
              id="image-mirror"
              icon={<KeyGlassIcon className="size-5" />}
              title={t('imageMirror.title')}
              description={t('imageMirror.description')}
              summary={t('imageMirror.summary')}
              keywords="image mirror artifactory proxy pull through cache prefix rules"
            >
              <Suspense fallback={null}>
                <ImageMirrorCard
                  credentialNames={credentials.map((c) => c.name)}
                />
              </Suspense>
            </SettingsSection>
            {extras ? <PackageRegistriesCard /> : null}
          </SettingsSectionList>
        </div>
      </SettingsPage>
    </PageTemplate>
  )
}

// Route-level fallback for the loader's pending phase, matching
// RegistryCredentialTable's own 6-column shape so the skeleton doesn't
// jump when real rows swap in.
function RegistryCredentialsPending() {
  return (
    <div className="space-y-6">
      <SettingsPageTitle id="registry-credentials" />
      <TableSkeleton columnCount={6} />
    </div>
  )
}
