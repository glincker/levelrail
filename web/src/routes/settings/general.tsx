import { lazy, Suspense, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { createFileRoute } from '@tanstack/react-router'
import { BrandMarkGlyph } from '../../components/BrandMarkGlyph'
import { Badge } from '@/components/ui/badge'
import { updatesQueryOptions } from '../../queries/updates'
import {
  ArrowRightGlassIcon,
  BookOpenGlassIcon,
  CircleCheckGlassIcon,
  CircleXGlassIcon,
  LayersGlassIcon,
  LinkGlassIcon,
  MailGlassIcon,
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
import {
  certificatesQueryOptions,
  useCertificates,
} from '../../queries/certificates'
import { formatBytes } from '@/lib/format'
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
const MultiServerSection = lazy(() =>
  import('@/components/settings/MultiServerSection').then((m) => ({
    default: m.MultiServerSection,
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
  trueLabel,
  falseLabel,
}: {
  label: string
  configured: boolean
  trueLabel?: string
  falseLabel?: string
}) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  return (
    <SettingRow label={label}>
      {configured ? (
        <span className="inline-flex items-center gap-1.5 text-sm text-green-700 dark:text-green-400">
          <CircleCheckGlassIcon className="size-5 text-tone-success" />
          {trueLabel ??
            t('general.sections.features.configured', {
              ns: 'settingsSections',
            })}
        </span>
      ) : (
        <span className="inline-flex items-center gap-1.5 text-sm text-muted-foreground">
          <CircleXGlassIcon className="size-5 text-tone-danger" />
          {falseLabel ??
            t('general.sections.features.notConfigured', {
              ns: 'settingsSections',
            })}
        </span>
      )}
    </SettingRow>
  )
}

function PlatformCard() {
  const { t } = useTranslation(['settings', 'settingsSections'])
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
  const { t } = useTranslation(['settings', 'settingsSections'])
  const { data: status } = useSystemStatus()
  const featureFlags = [
    status.secrets_configured,
    status.telemetry_configured,
    status.alerts_configured,
    status.docker_connected,
  ]
  const configuredCount = featureFlags.filter(Boolean).length
  const brand = useBrand()
  const updates = useQuery(updatesQueryOptions())
  const { data: certificates } = useCertificates()
  const platformName = brand.ShortName || brand.Name
  const platformSummary = updates.data
    ? `${platformName} ${updates.data.current_version}`
    : platformName
  const certAtRisk = certificates.filter((c) => c.status !== 'healthy').length
  const certSummary =
    certificates.length === 0
      ? t('general.sections.certificates.none', { ns: 'settingsSections' })
      : t('general.sections.certificates.summary', {
          ns: 'settingsSections',
          healthy: certificates.length - certAtRisk,
          total: certificates.length,
        })
  const total = status.data_dir_total_bytes
  const free = status.data_dir_free_bytes
  const diskSummary =
    total && free
      ? t('general.sections.storage.summary', {
          ns: 'settingsSections',
          used: formatBytes(total - free),
          total: formatBytes(total),
        })
      : null

  return (
    <GeneralPageShell>
      <SettingsPage pageKey="settings-general">
        <div className="space-y-3">
          <SettingsPageIndex
            label={t('general.sections.index', { ns: 'settingsSections' })}
          />
          <SettingsSectionList>
            <SettingsHealthCard>
              <DecisionEngineChip />
            </SettingsHealthCard>

            <SettingsSection
              id="platform"
              icon={<BrandMarkGlyph />}
              title={t('general.sections.platform.title', {
                ns: 'settingsSections',
              })}
              summary={platformSummary}
            >
              <PlatformCard />
            </SettingsSection>

            <SettingsSection
              id="features"
              icon={<CircleCheckGlassIcon size="1.4em" />}
              title={t('general.sections.features.title', {
                ns: 'settingsSections',
              })}
              description={t('general.sections.features.description', {
                ns: 'settingsSections',
              })}
              summary={t('general.sections.features.summary', {
                ns: 'settingsSections',
                configured: configuredCount,
                total: featureFlags.length,
              })}
              keywords={t('general.sections.features.keywords', {
                ns: 'settingsSections',
              })}
            >
              <SettingRows>
                <ConfiguredRow
                  label={t('general.sections.features.secrets', {
                    ns: 'settingsSections',
                  })}
                  configured={status.secrets_configured}
                />
                <ConfiguredRow
                  label={t('general.sections.features.telemetry', {
                    ns: 'settingsSections',
                  })}
                  configured={status.telemetry_configured}
                />
                <ConfiguredRow
                  label={t('general.sections.features.alerts', {
                    ns: 'settingsSections',
                  })}
                  configured={status.alerts_configured}
                />
                <ConfiguredRow
                  label={t('general.sections.features.docker', {
                    ns: 'settingsSections',
                  })}
                  configured={status.docker_connected}
                  trueLabel={t('general.sections.features.connected', {
                    ns: 'settingsSections',
                  })}
                  falseLabel={t('general.sections.features.notConnected', {
                    ns: 'settingsSections',
                  })}
                />
                {!status.docker_connected && status.docker_error ? (
                  <p className="py-3 text-xs text-muted-foreground">
                    {status.docker_error}
                  </p>
                ) : null}
              </SettingRows>
            </SettingsSection>

            <ModeSettingsCard />

            <SettingsSection
              id="appearance"
              icon={<ArrowRightGlassIcon size="1.4em" />}
              title={t('general.sections.appearance.title', {
                ns: 'settingsSections',
              })}
              summary={t('generalPage.appearanceLink.description')}
            >
              <AppearanceLinkCard embedded />
            </SettingsSection>

            {diskSummary ? (
              <SettingsSection
                id="storage"
                icon={<ServerGlassIcon size="1.4em" />}
                title={t('general.sections.storage.title', {
                  ns: 'settingsSections',
                })}
                summary={diskSummary}
              >
                <DiskUsageCard status={status} />
              </SettingsSection>
            ) : null}

            {status.docker_disk_usage ? (
              <DockerDiskUsageCard usage={status.docker_disk_usage} />
            ) : (
              <DockerCleanupFallbackCard />
            )}

            <BrandSettingsCard />

            <DeployUrlCopiesCard />

            <Suspense fallback={null}>
              <MultiServerSection />
            </Suspense>

            <SettingsSection
              id="volumes"
              icon={<LayersGlassIcon size="1.4em" />}
              title={t('general.sections.volumes.title', {
                ns: 'settingsSections',
              })}
              summary={t('general.sections.volumes.summary', {
                ns: 'settingsSections',
              })}
            >
              <Suspense fallback={null}>
                <OrphanedVolumesCard />
              </Suspense>
            </SettingsSection>

            <SettingsSection
              id="certificates"
              icon={<LinkGlassIcon size="1.4em" />}
              title={t('general.sections.certificates.title', {
                ns: 'settingsSections',
              })}
              summary={certSummary}
              attention={
                certAtRisk > 0
                  ? {
                      label: t('general.sections.certificates.attention', {
                        ns: 'settingsSections',
                        count: certAtRisk,
                      }),
                    }
                  : undefined
              }
            >
              <CertificatesCard embedded />
            </SettingsSection>

            {status.secrets_configured ? (
              <MasterKeyCard>
                <Suspense fallback={null}>
                  <EncryptionKeysCard />
                  <SecretBindingCard />
                </Suspense>
              </MasterKeyCard>
            ) : null}
          </SettingsSectionList>
          <PanelHost slot="settings" />
        </div>
      </SettingsPage>
    </GeneralPageShell>
  )
}
