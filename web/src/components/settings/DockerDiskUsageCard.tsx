import { LayersGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { SettingRow } from '../settingsKit/SettingRow'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { formatBytes } from '@/lib/format'
import type { DockerDiskUsage } from '@/queries/systemStatus'
import { CleanUpDockerDialog } from '@/components/CleanUpDockerDialog'

// the button actually performs.
function DockerUsageRow({
  label,
  totalBytes,
  reclaimableBytes,
}: {
  label: string
  totalBytes: number
  reclaimableBytes: number
}) {
  return (
    <SettingRow
      label={label}
      control={
        <span className="text-sm text-muted-foreground">
          {formatBytes(totalBytes)}
          {reclaimableBytes > 0 ? (
            <span className="ml-1.5 text-xs">
              ({formatBytes(reclaimableBytes)} reclaimable)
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
        label="Images"
        totalBytes={usage.images_total_bytes}
        reclaimableBytes={usage.images_reclaimable_bytes}
      />
      <DockerUsageRow
        label="Containers"
        totalBytes={usage.containers_total_bytes}
        reclaimableBytes={usage.containers_reclaimable_bytes}
      />
      <DockerUsageRow
        label="Volumes"
        totalBytes={usage.volumes_total_bytes}
        reclaimableBytes={usage.volumes_reclaimable_bytes}
      />
      <DockerUsageRow
        label="Build cache"
        totalBytes={usage.build_cache_total_bytes}
        reclaimableBytes={usage.build_cache_reclaimable_bytes}
      />
      <p className="px-4 py-3 text-xs text-muted-foreground">
        &ldquo;Reclaimable&rdquo; includes every currently unused resource,
        Docker&apos;s own accounting. Clean up now is more conservative: it only
        removes dangling images and anonymous volumes, never a tagged image kept
        for rollback or a named database volume, so the amount actually freed
        can be less than the reclaimable figure above.
      </p>
    </SettingsSection>
  )
}
