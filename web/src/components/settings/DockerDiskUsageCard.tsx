import { LayersGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { SettingRow } from '../settingsKit/SettingRow'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { formatBytes } from '@/lib/format'
import type { DockerDiskUsage } from '@/queries/systemStatus'
import { CleanUpDockerDialog } from '@/components/CleanUpDockerDialog'

function DockerUsageRow({
  label,
  totalBytes,
  reclaimableBytes,
}: {
  label: string
  totalBytes: number
  reclaimableBytes: number
}) {
  const { t } = useTranslation('settingsSections')
  return (
    <SettingRow
      className="py-2"
      label={label}
      control={
        <span className="text-sm text-muted-foreground">
          {formatBytes(totalBytes)}
          {reclaimableBytes > 0 ? (
            <span className="ml-1.5 text-xs">
              (
              {t('general.sections.docker.reclaimable', {
                size: formatBytes(reclaimableBytes),
              })}
              )
            </span>
          ) : null}
        </span>
      }
    />
  )
}

export function DockerDiskUsageCard({ usage }: { usage: DockerDiskUsage }) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const total =
    usage.images_total_bytes +
    usage.containers_total_bytes +
    usage.volumes_total_bytes +
    usage.build_cache_total_bytes
  const reclaimable =
    usage.images_reclaimable_bytes +
    usage.containers_reclaimable_bytes +
    usage.volumes_reclaimable_bytes +
    usage.build_cache_reclaimable_bytes
  return (
    <SettingsSection
      id="docker"
      icon={<LayersGlassIcon size="1.4em" />}
      title={t('general.sections.docker.title', { ns: 'settingsSections' })}
      description={t('general.sections.docker.description', {
        ns: 'settingsSections',
      })}
      summary={t('general.sections.docker.summary', {
        ns: 'settingsSections',
        total: formatBytes(total),
        reclaimable: formatBytes(reclaimable),
      })}
      keywords={t('general.sections.docker.keywords', {
        ns: 'settingsSections',
      })}
      actions={<CleanUpDockerDialog />}
    >
      <DockerUsageRow
        label={t('general.sections.docker.images', { ns: 'settingsSections' })}
        totalBytes={usage.images_total_bytes}
        reclaimableBytes={usage.images_reclaimable_bytes}
      />
      <DockerUsageRow
        label={t('general.sections.docker.containers', {
          ns: 'settingsSections',
        })}
        totalBytes={usage.containers_total_bytes}
        reclaimableBytes={usage.containers_reclaimable_bytes}
      />
      <DockerUsageRow
        label={t('general.sections.docker.volumes', { ns: 'settingsSections' })}
        totalBytes={usage.volumes_total_bytes}
        reclaimableBytes={usage.volumes_reclaimable_bytes}
      />
      <DockerUsageRow
        label={t('general.sections.docker.buildCache', {
          ns: 'settingsSections',
        })}
        totalBytes={usage.build_cache_total_bytes}
        reclaimableBytes={usage.build_cache_reclaimable_bytes}
      />
      <p className="px-4 py-3 text-xs text-muted-foreground">
        {t('general.sections.docker.note', { ns: 'settingsSections' })}
      </p>
    </SettingsSection>
  )
}
