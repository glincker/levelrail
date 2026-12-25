import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { CircleStopGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '../../hooks/useAbilities'
import { appStopsQueryOptions, useFixAppStops } from '../../queries/appStops'

// Lazy card beside Runtime options: how the app's stops end, why, and one measured fix.
export default function CleanStopCard({ appName }: { appName: string }) {
  const { t } = useTranslation('cleanStops')
  const { can } = useAbilities()
  const query = useQuery(appStopsQueryOptions(appName))
  const fix = useFixAppStops(appName)
  const [confirming, setConfirming] = useState(false)

  // A failed load must not look like a clean result.
  if (query.isError) {
    return (
      <Alert variant="destructive">
        <TriangleAlertGlassIcon />
        <AlertDescription>
          {t('loadError', { error: query.error.message })}
        </AlertDescription>
      </Alert>
    )
  }
  const data = query.data
  if (!data) return null
  const checking = data.check?.status === 'checking' || fix.isPending

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <CircleStopGlassIcon className="size-5" />
          {t('title')}
        </CardTitle>
        <CardDescription>
          {t(`state.${data.state}`, {
            forced: data.forced,
            stops: data.stops,
          })}
        </CardDescription>
      </CardHeader>
      {(data.reason || data.check || fix.isError) && (
        <CardContent className="space-y-3 text-sm">
          {data.reason && <p>{t(`reason.${data.reason}`)}</p>}
          {data.exec_line && (
            <code className="bg-muted block rounded-md px-3 py-2 break-all">
              {data.exec_line}
            </code>
          )}
          {data.fix && (
            <div className="space-y-2">
              <p>
                {t(`plan.${data.fix.field}`, {
                  from: data.fix.from,
                  to: data.fix.to,
                })}
              </p>
              {can('write:sensitive') && (
                <Button
                  size="sm"
                  disabled={checking}
                  onClick={() => setConfirming(true)}
                >
                  {checking ? t('checking') : t('fix')}
                </Button>
              )}
            </div>
          )}
          <ConfirmDialog
            open={confirming}
            onOpenChange={setConfirming}
            title={t('confirm.title', { app: appName })}
            consequences={[t('confirm.replacements'), t('confirm.downtime')]}
            confirmLabel={t('fix')}
            onConfirm={() => {
              setConfirming(false)
              fix.mutate(data)
            }}
          />
          {data.check && (
            <p role="status">
              {t(`check.${data.check.status}`, {
                seconds: data.check.seconds ?? '?',
              })}
            </p>
          )}
          {fix.isError && (
            <p role="alert" className="text-destructive">
              {fix.error.message}
            </p>
          )}
        </CardContent>
      )}
    </Card>
  )
}

// ref: de930443034f
