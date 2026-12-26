import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  cloudflareTunnelSettingsQueryOptions,
  useCloudflareTunnelSettings,
} from '../../queries/cloudflareTunnel'
import { CloudflareTunnelCard } from '../../components/CloudflareTunnelCard'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '../../components/settings/SettingsSkeletons'
import { OrphanedAddresses } from '../../components/tunnelPublish/OrphanedAddresses'
import { BrandTile } from '@/components/BrandLogoBadge'
import { PageTemplate } from '@/components/shell/PageTemplate'

// Instance-level, not scoped to one app: lives under routes/settings/
// next to email.tsx and github-app.tsx, the same reasoning those files'
// own header comments give for their placement. Covers only what
// internal/api's cloudflare-tunnel routes actually do: enabling/
// disabling the cloudflared container and viewing its connection
// status. Per-app hostname routing stays entirely on Cloudflare's own
// dashboard, out of scope here (see the backend package doc comment,
// internal/reconcile/cloudflaretunnel).
export const Route = createFileRoute('/settings/cloudflare-tunnel')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(cloudflareTunnelSettingsQueryOptions()),
  component: CloudflareTunnelSettingsPage,
  pendingComponent: CloudflareTunnelSettingsSkeleton,
})

function CloudflareTunnelSettingsSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton />
      <SettingsCardSkeleton rows={1} />
    </div>
  )
}

function CloudflareTunnelSettingsPage() {
  const { data: settings } = useCloudflareTunnelSettings()
  const { t } = useTranslation('cloudflareTunnel')

  return (
    <PageTemplate
      logo={<BrandTile name="cloudflare" label="Cloudflare" size="lg" />}
      title={t('title')}
      description={t('pageDescription')}
    >
      <OrphanedAddresses />
      <CloudflareTunnelCard settings={settings} />
    </PageTemplate>
  )
}
