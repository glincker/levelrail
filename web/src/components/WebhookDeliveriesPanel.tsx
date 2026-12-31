import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ExternalLinkGlassIcon,
  RefreshCwGlassIcon,
  WebhookGlassIcon,
} from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import {
  DELIVERY_MAX,
  DELIVERY_PAGE,
  useWebhookDeliveries,
} from '../queries/webhookDeliveries'
import { useGitSource } from '../queries/gitSources'
import { providerWebhooksUrl } from '../lib/webhookOutcome'
import type { WebhookDelivery } from '../types/webhookDelivery'
import type { AppDetail } from '../types/appDetail'
import { WebhookDeliveryRow } from './WebhookDeliveryRow'
import { DeliveryStrip } from './DeliveryStrip'
import { LoadError } from './LoadError'

function isFailedDelivery(d: WebhookDelivery): boolean {
  return !d.signature_valid || d.status_code >= 400 || Boolean(d.error)
}

export function WebhookDeliveriesPanel({ app }: { app: AppDetail }) {
  const { t } = useTranslation('gitSource')
  const [limit, setLimit] = useState(DELIVERY_PAGE)
  const deliveries = useWebhookDeliveries(app.name, limit)
  const [failedOnly, setFailedOnly] = useState(false)
  const failed = deliveries.data?.filter(isFailedDelivery) ?? []
  const showFailed = failedOnly && failed.length > 0
  const rows = showFailed ? failed : (deliveries.data ?? [])
  const source = useGitSource(app.name)
  const hooksUrl = source.data
    ? providerWebhooksUrl(
        source.data.repo_url,
        deliveries.data?.find((d) => d.signature_valid)?.provider,
      )
    : null

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <WebhookGlassIcon
            className="size-5 text-muted-foreground"
            aria-hidden="true"
          />
          {t('deliveries.title')}
        </CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <p className="text-sm text-muted-foreground">{t('deliveries.intro')}</p>

        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={deliveries.isFetching}
            onClick={() => {
              void deliveries.refetch()
            }}
          >
            <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
            {t('deliveries.refresh')}
          </Button>
          {hooksUrl ? (
            <Button
              size="sm"
              variant="outline"
              render={
                <a href={hooksUrl} target="_blank" rel="noopener noreferrer" />
              }
              nativeButton={false}
            >
              <ExternalLinkGlassIcon size="1.4em" aria-hidden="true" />
              {t('deliveries.providerSettings')}
            </Button>
          ) : null}
          {failed.length > 0 ? (
            <Button
              type="button"
              size="sm"
              variant={showFailed ? 'default' : 'outline'}
              aria-pressed={showFailed}
              onClick={() => {
                setFailedOnly((v) => !v)
              }}
            >
              {t('deliveries.failedOnly', { n: failed.length })}
            </Button>
          ) : null}
        </div>

        <DeliveryStrip
          deliveries={deliveries.data ?? []}
          isFailed={isFailedDelivery}
        />

        {deliveries.isLoading ? (
          <p className="text-sm text-muted-foreground">
            {t('deliveries.loading')}
          </p>
        ) : deliveries.error ? (
          <LoadError
            error={deliveries.error}
            onRetry={() => void deliveries.refetch()}
          />
        ) : deliveries.data && deliveries.data.length > 0 ? (
          <ul className="space-y-2">
            {rows.map((delivery) => (
              <WebhookDeliveryRow
                key={delivery.id}
                appName={app.name}
                delivery={delivery}
                hooksUrl={hooksUrl}
              />
            ))}
          </ul>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('deliveries.empty')}
          </p>
        )}
        {limit < DELIVERY_MAX && deliveries.data?.length === limit ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={deliveries.isFetching}
            onClick={() => {
              setLimit(DELIVERY_MAX)
            }}
          >
            {t('deliveries.showMore')}
          </Button>
        ) : null}
        {hooksUrl ? (
          <p className="text-xs text-muted-foreground">
            {t('deliveries.testHint')}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}
