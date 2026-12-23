import { LayersGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { SplitBar } from '../kit/SplitBar'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { formatBytes } from '@/lib/format'
import type { DockerDiskUsage } from '@/queries/systemStatus'
import { CleanUpDockerDialog } from '@/components/CleanUpDockerDialog'

export function DockerDiskUsageCard({ usage }: { usage: DockerDiskUsage }) {
  const { t } = useTranslation('settingsSections')
  const rows = [
    {
      id: 'images',
      total: usage.images_total_bytes,
      freeable: usage.images_reclaimable_bytes,
    },
    {
      id: 'containers',
      total: usage.containers_total_bytes,
      freeable: usage.containers_reclaimable_bytes,
    },
    {
      id: 'volumes',
      total: usage.volumes_total_bytes,
      freeable: usage.volumes_reclaimable_bytes,
    },
    {
      id: 'buildCache',
      total: usage.build_cache_total_bytes,
      freeable: usage.build_cache_reclaimable_bytes,
    },
  ] as const
  const max = Math.max(...rows.map((r) => r.total))
  const summary = t('general.sections.docker.summary', {
    total: formatBytes(rows.reduce((sum, r) => sum + r.total, 0)),
    reclaimable: formatBytes(rows.reduce((sum, r) => sum + r.freeable, 0)),
  })
  return (
    <SettingsSection
      id="docker"
      icon={<LayersGlassIcon size="1.4em" />}
      title={t('general.sections.docker.title')}
      description={summary}
      info={t('general.sections.docker.note')}
      summary={summary}
      keywords={t('general.sections.docker.keywords')}
      actions={<CleanUpDockerDialog />}
    >
      <ul className="space-y-4 px-4 py-4">
        {rows.map((r) => {
          const label = t(`general.sections.docker.${r.id}`)
          const freeable = t('general.sections.docker.reclaimable', {
            size: formatBytes(r.freeable),
          })
          return (
            <li
              key={r.id}
              className="grid grid-cols-[1fr_auto] items-center gap-x-4 gap-y-1.5 text-sm sm:grid-cols-[8rem_1fr_6rem_10rem]"
            >
              <span className="font-medium text-foreground">{label}</span>
              <SplitBar
                className="order-last col-span-2 sm:order-none sm:col-span-1"
                value={r.total}
                freeable={r.freeable}
                max={max}
                label={`${label}: ${formatBytes(r.total)}, ${freeable}`}
              />
              <span className="text-right text-foreground tabular-nums">
                {formatBytes(r.total)}
              </span>
              <span className="flex items-center gap-1.5 text-muted-foreground tabular-nums max-sm:hidden">
                {r.freeable > 0 ? (
                  <>
                    <span
                      aria-hidden="true"
                      className="size-2 shrink-0 rounded-full bg-tone-warning-solid"
                    />
                    {freeable}
                  </>
                ) : null}
              </span>
            </li>
          )
        })}
      </ul>
    </SettingsSection>
  )
}
