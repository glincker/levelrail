import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import { useRunBucketLifecycle } from '@/queries/storageBuckets'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RunBucketExpiryAction({ feed }: FixActionProps) {
  const bucketId = feed.params?.bucket_id
  if (!useAbilities().can('write') || !bucketId) return null
  return <Run bucketId={bucketId} name={feed.subject} />
}

function Run({ bucketId, name }: Readonly<{ bucketId: string; name: string }>) {
  const { t } = useTranslation('statusFix')
  const run = useRunBucketLifecycle()
  const done = useRefreshFeed()
  const [confirming, setConfirming] = useState(false)

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={run.isPending}
        aria-label={t('bucketExpiry.label', { name })}
        onClick={() => {
          run.reset()
          setConfirming(true)
        }}
      >
        {t('bucketExpiry.button')}
      </Button>
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('bucketExpiry.title', { name })}
        description={t('bucketExpiry.description')}
        confirmLabel={t('bucketExpiry.button')}
        pending={run.isPending}
        error={run.error?.message}
        onConfirm={() => {
          run.mutate(bucketId, {
            onSuccess: () => {
              setConfirming(false)
              done()
            },
          })
        }}
      />
    </>
  )
}

// ref: 1a6cdfd2fc25
