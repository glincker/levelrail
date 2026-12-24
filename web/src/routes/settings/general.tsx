import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { createFileRoute } from '@tanstack/react-router'
import {
  LayersGlassIcon,
  PaletteGlassIcon,
  ServerGlassIcon,
  ShieldCheckGlassIcon,
} from '@thesvg/ui-react'
import { RailLayout } from '../../components/shell/RailLayout'
import { SettingsSection } from '../../components/settingsKit/SettingsSection'
import {
  systemStatusQueryOptions,
  useSystemStatus,
} from '../../queries/systemStatus'
import {
  certificatesQueryOptions,
  useCertificates,
} from '../../queries/certificates'
import { useSettingsFixes } from '../../queries/fixit'
import { GeneralPageShell } from '../../components/settings/GeneralPageShell'
import { FeaturesSection } from '../../components/settings/general/FeaturesSection'
import { GeneralTabs } from '../../components/settings/general/GeneralTabs'
import { InstanceSection } from '../../components/settings/general/InstanceSection'
import { DockerCleanupFallbackCard } from '../../components/DockerCleanupFallbackCard'
import { DeployUrlCopiesCard } from '../../components/DeployUrlCopiesCard'
import { BrandSettingsCard } from '@/components/settings/BrandSettingsCard'
import {
  SettingsCardSkeleton,
  SettingsHeaderSkeleton,
} from '@/components/settings/SettingsSkeletons'
import { DiskUsageCard } from '@/components/settings/DiskUsageCard'
import { DockerDiskUsageCard } from '@/components/settings/DockerDiskUsageCard'
import { CertificatesCard } from '@/components/settings/CertificatesCard'
import { MasterKeyCard } from '@/components/settings/MasterKeyCard'
import { DecisionEngineChip } from '@/components/DecisionEngineChip'
import { SettingsHealthCard } from '@/components/settings/SettingsHealthCard'
import { ModeSettingsCard } from '@/components/mode/ModeSettingsCard'
import { AppearanceLinkButton } from '@/components/settings/AppearanceLinkCard'
import { PanelHost } from '../../components/plugins/PanelHost'

// Behind other tabs, split out to keep this route inside its chunk budget.
const MultiServerSection = lazy(() =>
  import('@/components/settings/MultiServerSection').then((m) => ({
    default: m.MultiServerSection,
  })),
)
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

export const Route = createFileRoute('/settings/general')({
  loader: ({ context: { queryClient } }) =>
    Promise.all([
      queryClient.ensureQueryData(systemStatusQueryOptions()),
      queryClient.ensureQueryData(certificatesQueryOptions()),
    ]),
  component: GeneralSettingsPage,
  pendingComponent: GeneralSettingsSkeleton,
})

function GeneralSettingsSkeleton() {
  return (
    <div className="space-y-3" aria-hidden="true">
      <SettingsHeaderSkeleton />
      <SettingsCardSkeleton headerIcon rows={3} rowVariant="line" />
      <SettingsCardSkeleton headerIcon rows={2} rowVariant="line" />
    </div>
  )
}

function GeneralSettingsPage() {
  const { t } = useTranslation('settingsSections')
  const { data: status } = useSystemStatus()
  const { data: certificates } = useCertificates()
  const { data: fixes } = useSettingsFixes()
  const [brandDirty, setBrandDirty] = useState(false)
  const certAtRisk = certificates.filter((c) => c.status !== 'healthy').length
  const failing = fixes?.some((f) => f.failing) ?? false

  const certificatesSection = (
    <SettingsSection
      id="certificates"
      icon={<ShieldCheckGlassIcon size="1.4em" />}
      title={t('general.sections.certificates.title')}
      attention={
        certAtRisk > 0
          ? {
              label: t('general.sections.certificates.attention', {
                count: certAtRisk,
              }),
            }
          : undefined
      }
    >
      <CertificatesCard embedded />
    </SettingsSection>
  )

  return (
    <GeneralPageShell>
      <GeneralTabs
        marks={{
          overview:
            failing || !status.docker_connected ? 'attention' : undefined,
          branding: brandDirty ? 'unsaved' : undefined,
          security: certAtRisk > 0 ? 'attention' : undefined,
        }}
        panels={{
          overview: (
            <RailLayout
              railLabel={t('general.sections.features.title')}
              rail={<FeaturesSection status={status} />}
            >
              <SettingsHealthCard>
                <DecisionEngineChip />
              </SettingsHealthCard>
              <InstanceSection />
              <PanelHost slot="settings" />
            </RailLayout>
          ),
          preferences: (
            <RailLayout
              railLabel={t('general.sections.deploy.title')}
              rail={
                <>
                  <DeployUrlCopiesCard />
                  <SettingsSection
                    id="appearance"
                    icon={<PaletteGlassIcon size="1.4em" />}
                    title={t('general.sections.appearance.title')}
                    actions={<AppearanceLinkButton />}
                  />
                </>
              }
            >
              <ModeSettingsCard />
              <Suspense fallback={null}>
                <MultiServerSection />
              </Suspense>
            </RailLayout>
          ),
          branding: <BrandSettingsCard onDirtyChange={setBrandDirty} />,
          storage: (
            <RailLayout
              railLabel={t('general.sections.storage.title')}
              rail={
                <SettingsSection
                  id="storage"
                  icon={<ServerGlassIcon size="1.4em" />}
                  title={t('general.sections.storage.title')}
                >
                  <DiskUsageCard status={status} />
                </SettingsSection>
              }
            >
              {status.docker_disk_usage ? (
                <DockerDiskUsageCard usage={status.docker_disk_usage} />
              ) : (
                <DockerCleanupFallbackCard />
              )}
              <SettingsSection
                id="volumes"
                icon={<LayersGlassIcon size="1.4em" />}
                title={t('general.sections.volumes.title')}
                info={t('general.sections.volumes.description')}
              >
                <Suspense fallback={null}>
                  <OrphanedVolumesCard />
                </Suspense>
              </SettingsSection>
            </RailLayout>
          ),
          security: status.secrets_configured ? (
            <RailLayout
              railLabel={t('general.sections.certificates.title')}
              rail={certificatesSection}
            >
              <MasterKeyCard>
                <Suspense fallback={null}>
                  <EncryptionKeysCard />
                  <SecretBindingCard />
                </Suspense>
              </MasterKeyCard>
            </RailLayout>
          ) : (
            certificatesSection
          ),
        }}
      />
    </GeneralPageShell>
  )
}
