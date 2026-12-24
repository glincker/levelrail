import { useTranslation } from 'react-i18next'
import { BroomGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { FillBar } from '@/components/kit/FillBar'
import { Button } from '@/components/ui/button'
import { SettingsSection } from '@/components/settingsKit/SettingsSection'
import { RuntimeSettingsButton } from '@/components/settingsKit/RuntimeSettingsButton'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../hooks/useIsRoot'
import { useDiskResilience, useFreeDiskSpace } from '../queries/diskResilience'
import type { DiskLevel, DiskVolume } from '../queries/diskResilience'

const LEVEL_VARIANT = {
  ok: 'success',
  low: 'warning',
  critical: 'destructive',
  unknown: 'muted',
} as const

const LEVEL_TONE = {
  ok: 'success',
  low: 'warning',
  critical: 'danger',
} as const

const MIB = 1024 * 1024

const LIMIT_KEYS = [
  'disk.low_free_mb',
  'disk.critical_free_mb',
  'disk.reserve_mb',
] as const

function formatMib(bytes: number): string {
  return bytes >= 1024 * MIB
    ? `${(bytes / (1024 * MIB)).toFixed(1)} GiB`
    : `${Math.round(bytes / MIB)} MiB`
}

function VolumeRow({ volume }: { volume: DiskVolume }) {
  const { t } = useTranslation('resilience')
  const level: DiskLevel = volume.level
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 px-4 py-3">
      <div className="min-w-0 space-y-0.5 wrap-anywhere">
        <p className="text-sm font-medium">
          {t(`disk.volume.${volume.name}`, { defaultValue: volume.name })}
        </p>
        <p className="text-sm text-muted-foreground">{volume.path}</p>
      </div>
      <div className="flex items-center gap-3 text-sm">
        {level !== 'unknown' && (
          <span className="text-muted-foreground">
            {t('disk.free', {
              free: formatMib(volume.free_bytes),
              total: formatMib(volume.total_bytes),
            })}
          </span>
        )}
        <Badge variant={LEVEL_VARIANT[level]}>{t(`disk.level.${level}`)}</Badge>
      </div>
      {level !== 'unknown' && volume.total_bytes > 0 ? (
        <FillBar
          className="basis-full"
          value={(1 - volume.free_bytes / volume.total_bytes) * 100}
          label={t(`disk.volume.${volume.name}`, { defaultValue: volume.name })}
          tone={LEVEL_TONE[level]}
        />
      ) : null}
    </li>
  )
}

/** DiskResilienceCard shows free space on the data and Docker volumes, with the Fix when it runs low. */
export function DiskResilienceCard() {
  const { t } = useTranslation('resilience')
  const { t: tSettings } = useTranslation(['settings', 'settingsSections'])
  const isRoot = useIsRoot()
  const { t: ti } = useTranslation('inlineSettings')
  const { data, isLoading, isError, refetch } = useDiskResilience()
  const free = useFreeDiskSpace()
  const needsFix = data !== undefined && data.worst !== 'ok'

  function freeSpace() {
    free.mutate(undefined, {
      onSuccess: (r) =>
        toast.add({
          title: t('disk.toast.freed', { size: formatMib(r.reclaimed_bytes) }),
          type: 'success',
        }),
      onError: (error) =>
        toast.add({
          title: t('disk.toast.errorTitle'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  const summary = data ? t(`disk.level.${data.worst}`) : t('disk.title')

  return (
    <SettingsSection
      id="disk-resilience"
      icon={<ServerGlassIcon className="size-5" />}
      title={t('disk.title')}
      info={t('disk.description')}
      summary={summary}
      attention={needsFix ? { label: summary } : undefined}
      actions={
        isRoot && data?.free_space_available ? (
          <Button
            variant={needsFix ? 'default' : 'outline'}
            size="sm"
            onClick={freeSpace}
            disabled={free.isPending}
          >
            <BroomGlassIcon size="1.4em" aria-hidden="true" />
            {free.isPending ? t('disk.freeing') : t('disk.freeAction')}
          </Button>
        ) : null
      }
      keywords={tSettings('systemPage.sections.keywords.disk', {
        ns: 'settingsSections',
      })}
    >
      {isLoading || isError || data?.refusing ? (
        <div className="space-y-3 p-4">
          {isLoading && <ListSkeleton rows={2} />}
          {isError && (
            <Alert variant="destructive">
              <AlertDescription>{t('disk.loadError')}</AlertDescription>
            </Alert>
          )}
          {data?.refusing && (
            <Alert variant="destructive">
              <AlertDescription>{t('disk.refusing')}</AlertDescription>
            </Alert>
          )}
        </div>
      ) : null}
      {data && (
        <>
          <ul className="divide-y divide-border">
            {data.volumes.map((v) => (
              <VolumeRow key={v.name} volume={v} />
            ))}
          </ul>
          <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
            <p className="min-w-0 flex-1 text-sm text-muted-foreground">
              {t('disk.thresholds', {
                low: formatMib(data.thresholds.low_free_bytes),
                critical: formatMib(data.thresholds.critical_free_bytes),
              })}
            </p>
            <RuntimeSettingsButton
              title={ti('titles.disk')}
              settingKeys={LIMIT_KEYS}
              onClosed={() => void refetch()}
            />
          </div>
        </>
      )}
    </SettingsSection>
  )
}
