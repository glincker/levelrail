import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ApiError } from '../../lib/apiError'
import { useNodeScaleInPreview } from '../../queries/nodeScaleIn'

// What a scale-in would remove. The server never destroys anything from here.
export function NodeScaleInCard() {
  const { t } = useTranslation('nodeCapacity')
  const preview = useNodeScaleInPreview()

  // Older or restricted control planes answer 403/404/501: show nothing.
  const status =
    preview.error instanceof ApiError ? preview.error.status : undefined
  if (status === 403 || status === 404 || status === 501) return null
  if (preview.isPending) return null

  const data = preview.data
  const candidates = data?.candidates ?? []
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('scaleIn.title')}</CardTitle>
        <CardDescription>{t('scaleIn.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {!data ? (
          <Alert variant="destructive">
            <AlertDescription className="flex flex-wrap items-center gap-2">
              {preview.error?.message}
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => void preview.refetch()}
              >
                {t('scaleIn.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : (
          <>
            {candidates.length === 0 ? (
              <p className="text-muted-foreground">
                {t('scaleIn.none', { minutes: data.idle_minutes })}
              </p>
            ) : (
              <>
                <ul className="divide-y divide-border">
                  {candidates.map((c) => (
                    <li
                      key={c.node_id}
                      className="flex flex-wrap items-center justify-between gap-2 py-2"
                    >
                      <Link
                        to="/nodes/$id"
                        params={{ id: c.node_id }}
                        className="font-medium hover:underline"
                      >
                        {c.node_name}
                      </Link>
                      <span className="text-muted-foreground">
                        {t('scaleIn.row', {
                          pool: c.pool,
                          minutes: c.idle_minutes,
                        })}
                        {' · '}
                        {c.monthly_price === undefined
                          ? t('scaleIn.priceUnknown')
                          : t('scaleIn.price', {
                              price: c.monthly_price.toFixed(2),
                            })}
                      </span>
                    </li>
                  ))}
                </ul>
                <p className="font-medium">
                  {t('scaleIn.saving', {
                    amount: data.monthly_saving.toFixed(2),
                  })}
                  {data.unpriced_candidates > 0
                    ? ` ${t('scaleIn.unpriced', { number: data.unpriced_candidates })}`
                    : null}
                </p>
              </>
            )}
            <p className="text-xs text-muted-foreground">
              {t(data.enabled ? 'scaleIn.on' : 'scaleIn.off')}{' '}
              <Link
                to="/settings/security-runtime"
                search={{ q: 'nodes.scale_in' }}
                className="underline underline-offset-2"
              >
                {t('scaleIn.settings')}
              </Link>
            </p>
          </>
        )}
      </CardContent>
    </Card>
  )
}

// ref: 4367e30bbb8e
