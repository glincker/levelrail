import { lazy, Suspense, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { createFileRoute } from '@tanstack/react-router'
import { BrandMarkGlyph } from '../../components/BrandMarkGlyph'
import { Badge } from '@/components/ui/badge'
import { updatesQueryOptions } from '../../queries/updates'
import {
  ActivityGlassIcon,
  ArrowRightGlassIcon,
  BookOpenGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  GlobeGlassIcon,
  KeyGlassIcon,
  LayersGlassIcon,
  LinkGlassIcon,
  MailGlassIcon,
  PaletteGlassIcon,
  ServerGlassIcon,
} from '@thesvg/ui-react'
import { CircleQuestionMarkGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { SettingRows } from '@/components/ui/setting-row'
import { SettingRow } from '../../components/settingsKit/SettingRow'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import {
  SettingsPage,
  SettingsPageIndex,
  SettingsSectionList,
} from '../../components/settingsKit/settingsPage'
import { useBrand } from '../../hooks/useBrand'
import {
  systemStatusQueryOptions,
  useSystemStatus,
} from '../../queries/systemStatus'
import { certificatesQueryOptions } from '../../queries/certificates'
import { GeneralPageShell } from '../../components/settings/GeneralPageShell'
import { DockerCleanupFallbackCard } from '../../components/DockerCleanupFallbackCard'
import { DeployUrlCopiesCard } from '../../components/DeployUrlCopiesCard'
import { BrandSettingsCard } from '@/components/settings/BrandSettingsCard'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '@/components/settings/SettingsSkeletons'
import {
  DiskUsageCard,
  DiskUsageSkeleton,
} from '@/components/settings/DiskUsageCard'
import { DockerDiskUsageCard } from '@/components/settings/DockerDiskUsageCard'
import { CertificatesCard } from '@/components/settings/CertificatesCard'
import { MasterKeyCard } from '@/components/settings/MasterKeyCard'
import { DecisionEngineChip } from '@/components/DecisionEngineChip'
import { SettingsHealthCard } from '@/components/settings/SettingsHealthCard'
import { ModeSettingsCard } from '@/components/mode/ModeSettingsCard'
import { AppearanceLinkCard } from '@/components/settings/AppearanceLinkCard'
import { PanelHost } from '../../components/plugins/PanelHost'

// Below the fold, split out to keep this route inside its chunk budget.
const OrphanedVolumesCard = lazy(() =>
  import('../../components/OrphanedVolumesCard').then((m) => ({
    default: m.OrphanedVolumesCard,
  })),
)
const EncryptionKeysCard = lazy(() =>
  import('@/components/settings/EncryptionKeysCard').then((m) => ({
    default: m.EncryptionKeysCard,
  })),
)
const SecretBindingCard = lazy(() =>
  import('../../components/SecretBindingCard').then((m) => ({
    default: m.SecretBindingCard,
  })),
)

// Platform info comes from the already-warm /api/v1/brand cache via
// useBrand() (primed by routes/__root.tsx's loader). Build version lives
// on its own page, Settings > Updates, not duplicated here.
export const Route = createFileRoute('/settings/general')({
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(systemStatusQueryOptions()),
      queryClient.ensureQueryData(certificatesQueryOptions()),
    ]),
  component: GeneralSettingsPage,
  pendingComponent: GeneralSettingsSkeleton,
})

// Approximates this page's own card sequence closely enough to avoid a
// layout jump; several cards only render once a backend feature is configured.
function GeneralSettingsSkeleton() {
  return (
    <div className="space-y-6" aria-hidden="true">
      <SettingsHeaderSkeleton />
      <SettingsCardSkeleton headerIcon rows={2} rowVariant="line" />
      <SettingsCardSkeleton rows={4} rowVariant="line" />
      <DiskUsageSkeleton />
      <SettingsCardSkeleton
        headerIcon
        headerAction
        rows={4}
        rowVariant="line"
      />
      <SettingsCardSkeleton headerIcon rows={1} rowVariant="line" />
      <SettingsCardSkeleton headerIcon rows={3} rowVariant="list" />
      <SettingsCardSkeleton headerIcon headerAction rows={0} />
      <SettingsCardSkeleton headerIcon rows={1} rowVariant="line" />
      <SettingsCardSkeleton rows={1} rowVariant="line" />
    </div>
  )
}

function ConfiguredRow({
  label,
  configured,
  trueLabel = 'Configured',
  falseLabel = 'Not configured',
}: {
  label: string
  configured: boolean
  trueLabel?: string
  falseLabel?: string
}) {
  return (
    <SettingRow label={label}>
      {configured ? (
        <span className="inline-flex items-center gap-1.5 text-sm text-green-700 dark:text-green-400">
          <CircleCheckGlassIcon className="size-5 text-tone-success" />
          {trueLabel}
        </span>
      ) : (
        <span className="inline-flex items-center gap-1.5 text-sm text-muted-foreground">
          <CircleXGlassIcon className="size-5 text-tone-danger" />
          {falseLabel}
        </span>
      )}
    </SettingRow>
  )
}

function PlatformCard() {
  const { t } = useTranslation('settings')
  const brand = useBrand()
  const updates = useQuery(updatesQueryOptions())
  const name = brand.ShortName || brand.Name
  const link = (href: string, icon: ReactNode, label: string) => (
    <Button
      variant="outline"
      size="sm"
      render={<a href={href} target="_blank" rel="noreferrer" />}
      nativeButton={false}
    >
      {icon}
      <span>{label}</span>
    </Button>
  )
  return (
    <Card size="sm">
      <CardContent className="flex flex-wrap items-center gap-3">
        <span className="flex size-8 shrink-0 items-center justify-center overflow-hidden rounded-lg bg-muted">
          <BrandMarkGlyph />
        </span>
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
          <span className="text-sm font-medium text-foreground">{name}</span>
          {updates.data ? (
            <span className="font-mono text-xs text-muted-foreground">
              {updates.data.current_version}
            </span>
          ) : null}
          {updates.data ? (
            <Badge
              variant={updates.data.update_available ? 'warning' : 'success'}
            >
              {updates.data.update_available
                ? t('generalPage.product.updateAvailable')
                : t('generalPage.product.upToDate')}
            </Badge>
          ) : null}
        </div>
        <div className="flex flex-wrap gap-2">
          {brand.DocsURL
            ? link(
                brand.DocsURL,
                <BookOpenGlassIcon size="1.4em" />,
                t('generalPage.product.docs'),
              )
            : null}
          {brand.SupportURL
            ? link(
                brand.SupportURL,
                <CircleQuestionMarkGlassIcon size="1.4em" />,
                t('generalPage.product.support'),
              )
            : null}
          {brand.SupportEmail
            ? link(
                `mailto:${brand.SupportEmail}`,
                <MailGlassIcon size="1.4em" />,
                t('generalPage.product.email'),
              )
            : null}
        </div>
      </CardContent>
    </Card>
  )
}

function GeneralSettingsPage() {
  const { t } = useTranslation('settings')
  const { data: status } = useSystemStatus()
  const featureFlags = [
    status.secrets_configured,
    status.telemetry_configured,
    status.alerts_configured,
    status.docker_connected,
  ]
  const configuredCount = featureFlags.filter(Boolean).length

  return (
    <GeneralPageShell>
      <SettingsPage pageKey="settings-general">
        <div className="space-y-3">
          <SettingsPageIndex label={t('general.sections.index')} />
          <SettingsSectionList>
            <SettingsSection
              id="health"
              icon={<ActivityGlassIcon size="1.4em" />}
              title={t('general.sections.health.title')}
            >
              <div className="space-y-(--glinr-page-gap)">
                <DecisionEngineChip />
                <SettingsHealthCard />
              </div>
            </SettingsSection>

            <SettingsSection
              id="platform"
              icon={<BrandMarkGlyph />}
              title={t('general.sections.platform.title')}
            >
              <PlatformCard />
            </SettingsSection>

            <SettingsSection
              id="features"
              icon={<CircleCheckGlassIcon size="1.4em" />}
              title={t('general.sections.features.title')}
              description={t('general.sections.features.description')}
              summary={t('general.sections.features.summary', {
                configured: configuredCount,
                total: featureFlags.length,
              })}
              keywords={t('general.sections.features.keywords')}
            >
              <SettingRows>
                <ConfiguredRow
                  label="Secrets (encrypted env vars)"
                  configured={status.secrets_configured}
                />
                <ConfiguredRow
                  label="Metrics and logs"
                  configured={status.telemetry_configured}
                />
                <ConfiguredRow
                  label="Alert rules"
                  configured={status.alerts_configured}
                />
                <ConfiguredRow
                  label="Docker daemon"
                  configured={status.docker_connected}
                  trueLabel="Connected"
                  falseLabel="Not connected"
                />
                {!status.docker_connected && status.docker_error ? (
                  <p className="py-3 text-xs text-muted-foreground">
                    {status.docker_error}
                  </p>
                ) : null}
              </SettingRows>
            </SettingsSection>

            <SettingsSection
              id="mode"
              icon={<LinkGlassIcon size="1.4em" />}
              title={t('general.sections.mode.title')}
            >
              <ModeSettingsCard />
            </SettingsSection>

            <SettingsSection
              id="appearance"
              icon={<ArrowRightGlassIcon size="1.4em" />}
              title={t('general.sections.appearance.title')}
            >
              <AppearanceLinkCard />
            </SettingsSection>

            <SettingsSection
              id="storage"
              icon={<ServerGlassIcon size="1.4em" />}
              title={t('general.sections.storage.title')}
            >
              <DiskUsageCard status={status} />
            </SettingsSection>

            <SettingsSection
              id="docker"
              icon={<LayersGlassIcon size="1.4em" />}
              title={t('general.sections.docker.title')}
            >
              {status.docker_disk_usage ? (
                <DockerDiskUsageCard usage={status.docker_disk_usage} />
              ) : (
                <DockerCleanupFallbackCard />
              )}
            </SettingsSection>

            <SettingsSection
              id="branding"
              icon={<PaletteGlassIcon size="1.4em" />}
              title={t('general.sections.branding.title')}
            >
              <BrandSettingsCard />
            </SettingsSection>

            <SettingsSection
              id="deploy"
              icon={<GlobeGlassIcon size="1.4em" />}
              title={t('general.sections.deploy.title')}
            >
              <DeployUrlCopiesCard />
            </SettingsSection>

            <SettingsSection
              id="volumes"
              icon={<LayersGlassIcon size="1.4em" />}
              title={t('general.sections.volumes.title')}
            >
              <Suspense fallback={null}>
                <OrphanedVolumesCard />
              </Suspense>
            </SettingsSection>

            <SettingsSection
              id="certificates"
              icon={<LinkGlassIcon size="1.4em" />}
              title={t('general.sections.certificates.title')}
            >
              <CertificatesCard />
            </SettingsSection>

            {status.secrets_configured ? (
              <SettingsSection
                id="secrets"
                icon={<KeyGlassIcon size="1.4em" />}
                title={t('general.sections.secrets.title')}
              >
                <MasterKeyCard />
                <Suspense fallback={null}>
                  <EncryptionKeysCard />
                  <SecretBindingCard />
                </Suspense>
              </SettingsSection>
            ) : null}
          </SettingsSectionList>
          <PanelHost slot="settings" />
        </div>
      </SettingsPage>
    </GeneralPageShell>
  )
}
