import { Suspense, lazy, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useRouter } from '@tanstack/react-router'
import { CircleAlertGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
} from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { assessDiskPressure } from '../lib/diskPressure'
import { formatBytes } from '../lib/format'
import { useDiskFloors } from '../queries/diskFloors'
import { useDockerHealthPoll } from '../queries/systemStatus'
import { useFixForCheck } from '../queries/fixit'
import { FixAction } from './fixit/FixAction'

const CleanUpDockerDialog = lazy(() =>
  import('./CleanUpDockerDialog').then((m) => ({
    default: m.CleanUpDockerDialog,
  })),
)

export function DiskPressureBanner() {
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

  return (
    <Alert
      variant={pressure.level === 'critical' ? 'destructive' : 'default'}
      className="rounded-none border-x-0 border-t-0"
    >
      <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
      <AlertTitle>
        {pressure.level === 'critical'
          ? t('pressure.critical', { defaultValue: 'Disk almost full' })
          : t('pressure.low', { defaultValue: 'Disk space is getting low' })}
      </AlertTitle>
      <AlertDescription>
        {t('pressure.free', {
          defaultValue: '{{size}} free ({{percent}}%) on the data volume.',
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
        <span className="mt-2 block">
          {diskFix ? (
            <FixAction fix={diskFix} />
          ) : (
            <Suspense fallback={null}>
              <CleanUpDockerDialog />
            </Suspense>
          )}
          {router ? (
            <Link
              to="/storage"
              className="ml-3 font-medium underline underline-offset-4"
            >
              {t('pressure.seeUsage', { defaultValue: 'See what uses disk' })}
            </Link>
          ) : null}
        </span>
      </AlertDescription>
      <AlertAction>
        <Button
          type="button"
          variant="ghost"
          size="icon-sm"
          aria-label={t('pressure.dismiss', {
            defaultValue: 'Dismiss for now',
          })}
          title={t('pressure.dismiss', { defaultValue: 'Dismiss for now' })}
          onClick={() => {
            setDismissedLevel(pressure.level)
          }}
        >
          <XGlassIcon size="1.4em" />
        </Button>
      </AlertAction>
    </Alert>
  )
}
