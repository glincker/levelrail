import { LoadError } from '@/components/LoadError'
import { ApiError } from '@/lib/apiError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { LockGlassIcon } from '@thesvg/ui-react'
import {
  Alert,
  AlertAction,
  AlertDescription,
  AlertTitle,
} from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { deployAttemptsQueryOptions } from '../queries/deployAttempts'
import { usePublishLock, usePublishLockActions } from '../queries/publishLock'
import { RelativeTime } from './kit'

// PublishLockBanner explains why new builds are not going live.
export function PublishLockBanner({ appName }: { appName: string }) {
  const { t } = useTranslation('deploySafety')
  const lock = usePublishLock(appName)
  const { data } = lock
  const { unlock } = usePublishLockActions(appName)
  const status = lock.error instanceof ApiError ? lock.error.status : 0
  if (lock.isError && !data && status !== 404 && status !== 501) {
    return <LoadError error={lock.error} onRetry={() => void lock.refetch()} />
  }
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
        <div className="flex flex-wrap items-center justify-end gap-2">
          {held > 0 ? <PublishNewest appName={appName} /> : null}
          <Button
            size="sm"
            variant="outline"
            disabled={unlock.isPending}
            onClick={() => unlock.mutate()}
          >
            {t('publishLock.unlock')}
          </Button>
        </div>
      </AlertAction>
    </Alert>
  )
}

function PublishNewest({ appName }: { appName: string }) {
  const { t } = useTranslation('deploySafety')
  const attempts = useQuery(deployAttemptsQueryOptions(appName)).data
  const { publish } = usePublishLockActions(appName)
  // Only when the newest good build is the held one, so this never publishes something older than what is live.
  const newest = attempts?.find((a) => a.status === 'succeeded')
  if (newest?.publish_state !== 'held') return null
  return (
    <>
      <Button
        size="sm"
        disabled={publish.isPending}
        onClick={() => publish.mutate(newest.id)}
      >
        {t('publishLock.publishNewest')}
      </Button>
      {publish.error ? (
        <p role="alert" className="w-full text-xs text-destructive">
          {publish.error.message}
        </p>
      ) : null}
    </>
  )
}
