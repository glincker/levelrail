import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useResendFailedBucketWebhook } from '../../queries/webhookCatchup'

export default function BucketResendFailed({
  bucketId,
  hookId,
}: Readonly<{ bucketId: string; hookId: string }>) {
  const { t } = useTranslation('webhookCatchup')
  const resend = useResendFailedBucketWebhook(bucketId, hookId)
  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={resend.isPending}
        onClick={() => resend.mutate()}
      >
        {t('resendFailed')}
      </Button>
      {resend.data ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('queued', { count: resend.data.queued })}
        </p>
      ) : null}
      {resend.isError ? (
        <p role="alert" className="text-xs text-destructive">
          {resend.error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: 6124d9a16a3e
