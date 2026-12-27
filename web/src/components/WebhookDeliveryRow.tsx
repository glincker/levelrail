import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { toast } from '@/components/ui/toast'
import { useReplayWebhookDelivery } from '../queries/webhookDeliveries'
import type { WebhookDelivery } from '../types/webhookDelivery'
import { deliveryOutcome, deliveryHeadSha } from '../lib/webhookOutcome'
import { formatDateTime } from '@/lib/formatDate'
import { GitSkippedDeploy } from './GitSkippedDeploy'

export function WebhookDeliveryRow({
  appName,
  delivery,
  hooksUrl,
}: Readonly<{
  appName: string
  delivery: WebhookDelivery
  hooksUrl: string | null
}>) {
  const replay = useReplayWebhookDelivery(appName)
  const { t } = useTranslation('gitSource')
  const [showPayload, setShowPayload] = useState(false)
  const outcome = deliveryOutcome(delivery)
  // The path filter would skip a replay again, so it gets its own deploy.
  const skippedSha =
    outcome.reason === 'pathFilter' ? deliveryHeadSha(delivery) : null

  function handleReplay() {
    replay.mutate(delivery.id, {
      onSuccess: (result) => {
        toast.add({
          title: t('deliveries.replayed'),
          description: result.message.trim(),
          type: result.status < 400 ? 'success' : 'error',
        })
      },
      onError: (error) => {
        toast.add({
          title: t('deliveries.replayFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <li className="rounded-lg border border-border p-2.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="font-mono text-xs text-muted-foreground">
            {delivery.id}
          </span>
          <Badge variant="muted" className="rounded-full">
            {delivery.provider}
          </Badge>
          <span className="text-xs text-muted-foreground">
            {delivery.event_type}
          </span>
          <Badge
            variant={delivery.signature_valid ? 'success' : 'destructive'}
            className="rounded-full"
          >
            {delivery.signature_valid
              ? t('deliveries.verified')
              : t('deliveries.unverified')}
          </Badge>
          {!delivery.matched ? (
            <Badge variant="warning" className="rounded-full">
              {t('deliveries.noSource')}
            </Badge>
          ) : null}
          <Badge
            variant={delivery.status_code < 400 ? 'success' : 'destructive'}
            className="rounded-full"
          >
            {delivery.status_code}
          </Badge>
          {outcome.state !== 'other' ? (
            <Badge
              variant={outcome.state === 'skipped' ? 'warning' : 'success'}
              className="rounded-full"
            >
              {t(`deliveries.outcome.${outcome.state}`)}
            </Badge>
          ) : null}
        </div>
        <div className="flex items-center gap-2">
          <span className="text-xs text-muted-foreground">
            {formatDateTime(new Date(delivery.received_at))}
          </span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={replay.isPending || !delivery.signature_valid}
            onClick={handleReplay}
          >
            <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
            {replay.isPending
              ? t('deliveries.replaying')
              : t('deliveries.replay')}
          </Button>
        </div>
      </div>
      {delivery.error ? (
        <p className="mt-1.5 text-xs text-destructive">{delivery.error}</p>
      ) : outcome.reason ? (
        <p className="mt-1.5 text-xs text-muted-foreground">
          {t(`deliveries.reason.${outcome.reason}`, outcome.values)}
        </p>
      ) : delivery.note ? (
        <p className="mt-1.5 text-xs text-muted-foreground">{delivery.note}</p>
      ) : null}
      {!delivery.signature_valid ? (
        <div className="mt-1 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
          <span>{t('deliveries.rejectedHint')}</span>
          {hooksUrl ? (
            <a
              href={hooksUrl}
              target="_blank"
              rel="noopener noreferrer"
              className={buttonVariants({ variant: 'outline', size: 'sm' })}
            >
              {t('deliveries.fixAtProvider')}
            </a>
          ) : null}
        </div>
      ) : null}
      {skippedSha ? (
        <div className="mt-1.5">
          <GitSkippedDeploy appName={appName} sha={skippedSha} />
        </div>
      ) : null}
      <div className="mt-1.5 flex flex-wrap items-center gap-2">
        {delivery.attempt_id ? (
          <Link
            to="/apps/$name/deploys/$deployId/logs"
            params={{ name: appName, deployId: delivery.attempt_id }}
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('deliveries.viewDeploy')}
          </Link>
        ) : null}
        <Button
          type="button"
          size="sm"
          variant="outline"
          aria-expanded={showPayload}
          onClick={() => setShowPayload((v) => !v)}
        >
          {delivery.payload_truncated
            ? t('deliveries.payloadTruncated')
            : t('deliveries.payload')}
        </Button>
      </div>
      {showPayload ? (
        <CodeBlock
          className="mt-1.5 text-xs"
          code={delivery.payload || t('deliveries.payloadEmpty')}
          wrap
          maxHeight="md"
        />
      ) : null}
    </li>
  )
}

// ref: bb994f915e13
