import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useResendFailedBucketWebhook } from '@/queries/webhookCatchup'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function ResendBucketWebhookAction({ feed }: FixActionProps) {
  const bucket = feed.params?.bucket_id
  const hook = feed.params?.webhook_id
  return useAbilities().can('write') && bucket && hook ? (
    <Resend bucket={bucket} hook={hook} name={feed.subject} />
  ) : null
}

function Resend({
  bucket,
  hook,
  name,
}: Readonly<{ bucket: string; hook: string; name: string }>) {
  const { t } = useTranslation('statusFix')
  const { t: tc } = useTranslation('webhookCatchup')
  const resend = useResendFailedBucketWebhook(bucket, hook)
  const refresh = useRefreshFeed()
  return (
    <>
      <Button
        size="sm"
        disabled={resend.isPending || resend.isSuccess}
        aria-label={t('bucketResend.label', { name })}
        onClick={() => {
          resend.mutate(undefined, { onSuccess: refresh })
        }}
      >
        {t('bucketResend.button')}
      </Button>
      {resend.data ? (
        <span role="status" className="text-xs text-muted-foreground">
          {tc('queued', { count: resend.data.queued })}
        </span>
      ) : null}
      <ActionError error={resend.error} />
    </>
  )
}

// ref: 917d5ff8d0bb
