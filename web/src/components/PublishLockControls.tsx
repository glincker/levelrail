import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
} from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { usePublishLock, usePublishLockActions } from '../queries/publishLock'
import { RelativeTime } from './kit'

// PublishLockBanner explains why new builds are not going live.
export function PublishLockBanner({ appName }: { appName: string }) {
  const { t } = useTranslation('deploySafety')
  const { data } = usePublishLock(appName)
  const { unlock } = usePublishLockActions(appName)
  if (!data?.locked) {
    return null
  }
  const held = data.held_builds.length
  return (
    <Alert className="border-tone-warning-border bg-tone-warning-soft">
      <LockGlassIcon size="1.4em" />
      <AlertTitle>{t('publishLock.bannerTitle')}</AlertTitle>
      <AlertDescription>
        {t('publishLock.bannerBody', {
          by: data.locked_by || '-',
          count: held,
        })}
        {data.locked_at ? (
          <>
            {' '}
            <RelativeTime at={data.locked_at} />
          </>
        ) : null}
        {data.reason
          ? ` ${t('publishLock.reason', { reason: data.reason })}`
          : ''}
      </AlertDescription>
      <AlertAction>
        <Button
          size="sm"
          variant="outline"
          disabled={unlock.isPending}
          onClick={() => unlock.mutate()}
        >
          {t('publishLock.unlock')}
        </Button>
      </AlertAction>
    </Alert>
  )
}
