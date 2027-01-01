import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { BackupProviderTile } from '@/components/BackupProviderTile'
import { useBackupTargetsOptional } from '../../../queries/backupTargets'
import { useBackupHealth } from '../../../queries/backupProtection'
import type { BackupCoverage } from '../../../types/backupCoverage'
import { resourcesOn } from './todayModel'
import { useTargetProbes } from './useTargetProbes'
import { ClipReveal } from '@/components/ui/ClipReveal'

/** DestinationMap draws where copies of this server's data end up. */
export function DestinationMap({ data }: { data: BackupCoverage }) {
  const { t } = useTranslation(['backupsToday', 'targetProbes'])
  const details = useBackupTargetsOptional().data
  const probes = useTargetProbes().data
  const protection = useBackupHealth().data?.targets
  return (
    <section
      aria-labelledby="destination-map-title"
      className="rounded-lg border border-border p-3"
    >
      <h2 id="destination-map-title" className="text-sm font-semibold">
        {t('map.title')}
      </h2>
      <p className="mt-2 flex items-center gap-2 text-sm">
        <ServerGlassIcon className="size-5" aria-hidden="true" />
        {t('map.thisServer')}
      </p>
      <ul className="ml-2.5 border-l-2 border-dashed border-border">
        {data.targets.map((target) => {
          const probe = Array.isArray(probes)
            ? probes.find((p) => p.target_id === target.id)
            : undefined
          const level = protection?.find(
            (p) => p.target_id === target.id,
          )?.level
          const detail = details?.find((d) => d.id === target.id)
          return (
            <li key={target.id} className="relative pt-2 pl-5">
              <span
                aria-hidden="true"
                className="absolute top-1/2 left-0 h-0.5 w-4 bg-border"
              />
              <div className="flex items-center gap-2 rounded-md border border-border bg-card px-2 py-1.5">
                <BackupProviderTile
                  provider={detail?.provider ?? 'custom'}
                  endpoint={detail?.endpoint}
                  label={target.name}
                />
                <div className="min-w-0 flex-1">
                  <Link
                    to="/backups"
                    search={{ tab: 'destinations' }}
                    className="block truncate text-sm font-medium underline-offset-2 hover:underline focus-visible:underline"
                  >
                    <ClipReveal text={target.name} />
                    {target.name}
                  </Link>
                  <p className="text-xs text-muted-foreground">
                    {t('map.holds', {
                      count: resourcesOn(data.resources, target.id),
                    })}
                    {target.provider === 'local'
                      ? ` · ${t('map.sameDisk')}`
                      : ''}
                  </p>
                </div>
                {probe?.last_checked_at ? (
                  <Badge variant={probe.healthy ? 'success' : 'warning'}>
                    {probe.healthy
                      ? t('targetProbes:ok')
                      : t('targetProbes:down')}
                  </Badge>
                ) : null}
                {level === 'locked' || level === 'versioned' ? (
                  <Badge variant="outline">{t(`map.level.${level}`)}</Badge>
                ) : null}
              </div>
            </li>
          )
        })}
      </ul>
      <Link
        to="/settings/backup-targets"
        className="mt-2 inline-block text-sm underline underline-offset-2"
      >
        {t('next.addDestination')}
      </Link>
    </section>
  )
}

// ref: ac5fc8c8c139
