import { useState } from 'react'
import { DemoInstallState } from '@/components/demo/DemoInstallState'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ApiError, isDemoFinalError } from '../lib/apiError'
import { errorReport } from '../lib/errorReport'
import { useErrorText } from '../lib/errorText'
import { useApplyFix } from '../queries/fixit'
import { dockerIntegrationKeys } from '../queries/dockerIntegration'

const DOCKER_CODE = 'docker_unavailable'

// Renders any request error: typed ones get their fix or re-check button,
// generic ones get a request id the operator can quote.
export function ApiErrorAlert({
  error,
  onFixed,
}: {
  error: unknown
  onFixed?: () => void
}) {
  const { t } = useTranslation('common')
  const qc = useQueryClient()
  const apply = useApplyFix()
  const [copied, setCopied] = useState(false)
  const [detailsCopied, setDetailsCopied] = useState(false)
  const api = error instanceof ApiError ? error : undefined
  const { message, action, raw } = useErrorText()(error)

  async function runFix(id: string) {
    await apply.mutateAsync({ id })
    onFixed?.()
  }

  function recheck() {
    void qc
      .invalidateQueries({ queryKey: dockerIntegrationKeys.health })
      .then(() => onFixed?.())
  }

  function copyId(id: string) {
    void navigator.clipboard
      .writeText(id)
      .then(() => {
        setCopied(true)
      })
      .catch(() => undefined)
  }

  function copyDetails() {
    void navigator.clipboard
      .writeText(errorReport(error, t('routeError.detailsHeader')))
      .then(() => {
        setDetailsCopied(true)
      })
      .catch(() => undefined)
  }

  if (isDemoFinalError(error)) return <DemoInstallState />

  return (
    <Alert variant="danger" data-testid="api-error-alert">
      <TriangleAlertGlassIcon size="1.7em" aria-hidden="true" />
      <AlertDescription className="space-y-2">
        <p>
          {raw ? (
            <span className="font-medium">{t('apiError.whatThisMeans')} </span>
          ) : null}
          {message}
        </p>
        {action ? <p className="text-muted-foreground">{action}</p> : null}
        {raw ? (
          <p className="break-words font-mono text-xs text-muted-foreground">
            {raw}
          </p>
        ) : null}
        <div className="flex flex-wrap items-center gap-2">
          {api?.fix ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={apply.isPending}
              onClick={() => {
                void runFix(api.fix?.id ?? '')
              }}
            >
              {apply.isPending ? t('apiError.fixing') : api.fix.label}
            </Button>
          ) : null}
          {api?.code === DOCKER_CODE ? (
            <Button type="button" size="sm" variant="outline" onClick={recheck}>
              {t('apiError.recheckDocker')}
            </Button>
          ) : null}
          {api?.requestId ? (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              aria-label={t('apiError.copyRequestId')}
              onClick={() => {
                copyId(api.requestId ?? '')
              }}
            >
              <CopyGlassIcon size="1.4em" aria-hidden="true" />
              {copied
                ? t('apiError.copied')
                : t('apiError.requestId', { id: api.requestId })}
            </Button>
          ) : null}
          <Button type="button" size="sm" variant="ghost" onClick={copyDetails}>
            {detailsCopied ? (
              <CheckGlassIcon size="1.4em" aria-hidden="true" />
            ) : (
              <CopyGlassIcon size="1.4em" aria-hidden="true" />
            )}
            {detailsCopied ? t('routeError.copied') : t('routeError.copy')}
          </Button>
        </div>
        {apply.isError ? <p>{t('apiError.fixFailed')}</p> : null}
      </AlertDescription>
    </Alert>
  )
}
