import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { tailscaleQueryOptions, useTailscale } from '../../queries/tailscale'
import { TailscaleCard } from '../../components/tailscale/TailscaleCard'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '../../components/settings/SettingsSkeletons'
import { BrandTile } from '@/components/BrandLogoBadge'
import { PageTemplate } from '@/components/shell/PageTemplate'

export const Route = createFileRoute('/settings/tailscale')({
  loader: ({ context: { queryClient } }) =>
    queryClient.ensureQueryData(tailscaleQueryOptions()),
  component: TailscaleSettingsPage,
  pendingComponent: TailscaleSettingsSkeleton,
})

function TailscaleSettingsSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton />
      <SettingsCardSkeleton rows={1} />
    </div>
  )
}

function TailscaleSettingsPage() {
  const { data: settings } = useTailscale()
  const { t } = useTranslation('tailscale')

  return (
    <PageTemplate
      logo={<BrandTile name="tailscale" label="Tailscale" size="lg" />} // i18n-ignore
      title={t('title')}
      description={t('pageDescription')}
    >
      <TailscaleCard settings={settings} />
    </PageTemplate>
  )
}
