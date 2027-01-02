import { Suspense, lazy, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useRouter } from '@tanstack/react-router'
import { CircleAlertGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { FillBar } from '@/components/kit/FillBar'
import { TONE } from '@/components/kit/tone'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { assessDiskPressure } from '../lib/diskPressure'
import { formatBytes } from '../lib/format'
import { useDiskFloors } from '../queries/diskFloors'
import { useDockerHealthPoll } from '../queries/systemStatus'
import { useFixForCheck } from '../queries/fixit'
import { useDiskHistory } from '../queries/diskHistory'
import { MIN_FORECAST_DAYS } from './storage/trendModel'
import { FixAction } from './fixit/FixAction'

const CleanUpDockerDialog = lazy(() =>
  import('./CleanUpDockerDialog').then((m) => ({
    default: m.CleanUpDockerDialog,
  })),
)

// Mounted only while the banner shows, so a healthy server never asks for history.
function DiskForecastLine({ canLink }: { canLink: boolean }) {
  const { t } = useTranslation('liftDisk', { useSuspense: false })
  const forecast = useDiskHistory(30).data?.forecast
  const days =
    forecast && forecast.basis_days >= MIN_FORECAST_DAYS
      ? (forecast.days_until_full_min ?? forecast.days_until_full)
      : null
  if (days === null) return null
  return (
    <span className="mt-2 flex flex-wrap items-center gap-3">
      <span>
        {t('fullIn', {
          defaultValue: 'Full in about {{days}} days at the current rate.',
          days: Math.max(1, Math.round(days)),
        })}
      </span>
      {canLink ? (
        <Link
          to="/storage"
          search={{ drawer: 'cleanup' }}
          className={buttonVariants({ size: 'sm', variant: 'outline' })}
        >
          {t('review', { defaultValue: 'Review cleanup' })}
        </Link>
      ) : null}
    </span>
  )
}

export function DiskPressureBanner({
  onStoragePage = false,
}: {
  onStoragePage?: boolean
} = {}) {
  const { data } = useDockerHealthPoll()
  const floors = useDiskFloors()
  const diskFix = useFixForCheck('disk_space')
  const [dismissedLevel, setDismissedLevel] = useState<string>()
  const pressure = data ? assessDiskPressure(data, floors) : undefined
  // No suspense: the banner must show in the shell before the namespace arrives.
  const { t } = useTranslation('cleanup', { useSuspense: false })
  const router = useRouter({ warn: false })

  if (!pressure || pressure.level === 'ok') {
    return null
  }
  if (dismissedLevel === pressure.level) {
    return null
  }

  const tone = pressure.level === 'critical' ? 'danger' : 'warning'
  const usedPercent = Math.round(100 - pressure.freePercent)
  const dismissLabel = t('pressure.dismiss', {
    defaultValue: 'Dismiss for now',
  })

  return (
    <Card
      role="alert"
      size="sm"
      className={cn(
        'mb-4 shrink-0 rounded-xl ring-0 border',
        TONE[tone].border,
      )}
    >
      <CardContent className="flex items-start gap-3">
        <span
          aria-hidden="true"
          className={cn(
            'flex size-8 shrink-0 items-center justify-center rounded-full',
            TONE[tone].soft,
            TONE[tone].text,
          )}
        >
          <CircleAlertGlassIcon className="size-4.5" />
        </span>
        {/* A fix panel is too wide to sit beside the text, so it stays below. */}
        <div
          className={cn(
            'flex min-w-0 flex-1 flex-col gap-3',
            !diskFix && 'sm:flex-row sm:items-center',
          )}
        >
          <div className="min-w-0 flex-1 space-y-1.5">
            <p className="font-medium">
              {pressure.level === 'critical'
                ? t('pressure.critical', { defaultValue: 'Disk almost full' })
                : t('pressure.low', {
                    defaultValue: 'Disk space is getting low',
                  })}
            </p>
            <p className="text-muted-foreground wrap-anywhere">
              {t('pressure.free', {
                defaultValue:
                  '{{size}} free ({{percent}}%) on the data volume.',
                size: formatBytes(pressure.freeBytes),
                percent: pressure.freePercent.toFixed(1),
              })}{' '}
              {pressure.reclaimableBytes > 0
                ? `${t('pressure.reclaimable', {
                    defaultValue:
                      'About {{size}} of unused Docker data can be reclaimed.',
                    size: formatBytes(pressure.reclaimableBytes),
                  })} `
                : ''}
              {t('pressure.risk', {
                defaultValue: 'Builds and deploys may fail if it runs out.',
              })}
              <DiskForecastLine canLink={Boolean(router)} />
            </p>
            <FillBar
              value={usedPercent}
              tone={tone}
              label={t('pressure.meter', {
                defaultValue: '{{percent}}% of disk used',
                percent: usedPercent,
              })}
              className="max-w-md"
            />
          </div>
          <div
            className={cn(
              'flex flex-wrap items-center gap-3',
              diskFix ? '' : 'sm:shrink-0 sm:justify-end',
            )}
          >
            {diskFix ? (
              <div className="w-full">
                <FixAction fix={diskFix} compact />
              </div>
            ) : (
              <Suspense fallback={null}>
                <CleanUpDockerDialog />
              </Suspense>
            )}
            {router && !onStoragePage ? (
              <Link
                to="/storage"
                className="font-medium underline underline-offset-4"
              >
                {t('pressure.seeUsage', { defaultValue: 'See what uses disk' })}
              </Link>
            ) : null}
          </div>
        </div>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          className="shrink-0"
          aria-label={dismissLabel}
          title={dismissLabel}
          onClick={() => {
            setDismissedLevel(pressure.level)
          }}
        >
          <XGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
      </CardContent>
    </Card>
  )
}
