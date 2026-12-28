import { createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { SettingsPanelGrid } from '../../components/settingsKit/settingsPage'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Banner } from '@/components/ui/banner'
import { Badge } from '@/components/ui/badge'
import {
  oauthSettingsQueryOptions,
  type OAuthProviderSettings,
} from '../../queries/oauth'
import { LoadError } from '@/components/LoadError'
import { OAuthProviderRow } from '../../components/OAuthProviderRow'
import { OAuthRail } from '../../components/settings/OAuthRail'
import { connectionState } from '../../lib/oauthProviders'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '@/components/settings/SettingsSkeletons'

// AbilityRoot-gated server-side (PUT /api/v1/settings/oauth/{provider}),
// same precedent as /settings/ingress: configures Google/GitHub sign-in.
export const Route = createFileRoute('/settings/oauth')({
  // Prefetch never throws, so a failed load is shown by the page with a retry.
  loader: ({ context: { queryClient } }) =>
    queryClient.prefetchQuery(oauthSettingsQueryOptions()),
  component: OAuthSettingsPage,
  pendingComponent: OAuthSettingsSkeleton,
})

function OAuthSettingsSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton icon />
      <SettingsCardSkeleton description={false} rows={3} />
      <SettingsCardSkeleton description={false} rows={3} />
    </div>
  )
}

// Providers already set up come first.
const STATE_ORDER = { connected: 0, disabled: 1, unconfigured: 2 } as const

function OAuthSettingsPage() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const query = useQuery(oauthSettingsQueryOptions())

  if (query.data) return <OAuthSettingsView settings={query.data} />
  if (query.isError) {
    return (
      <LoadError
        title={t('oauthPage.loadError')}
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    )
  }
  return <OAuthSettingsSkeleton />
}

function OAuthSettingsView({
  settings,
}: {
  settings: OAuthProviderSettings[]
}) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const sorted = [...settings].sort(
    (a, b) => STATE_ORDER[connectionState(a)] - STATE_ORDER[connectionState(b)],
  )
  const connected = settings.filter(
    (s) => connectionState(s) === 'connected',
  ).length

  return (
    <PageTemplate
      icon={<KeyGlassIcon size="1.4em" />}
      eyebrow={t('oauthPage.eyebrow')}
      title={t('oauthPage.title')}
      description={t('oauthPage.description')}
      aside={<OAuthRail settings={settings} />}
      asideLabel={t('oauthPage.rail.label')}
      status={
        <Badge variant={connected > 0 ? 'success' : 'muted'}>
          {t('oauthPage.connectedCount', { count: connected })}
        </Badge>
      }
      banners={
        <Banner
          variant="info"
          dismissId="settings.oauth.callback-urls"
          title={t('oauthPage.banner.title')}
        >
          {t('oauthPage.banner.body')}
        </Banner>
      }
    >
      <SettingsPanelGrid>
        {sorted.map((s) => (
          <OAuthProviderRow key={s.provider} settings={s} />
        ))}
      </SettingsPanelGrid>
    </PageTemplate>
  )
}
