import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { DemoInstallState } from '@/components/demo/DemoInstallState'
import { QuotaReachedHint } from '@/components/teams/QuotaReachedHint'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ApiError, isDemoFinalError } from '../lib/apiError'
import { errorReport } from '../lib/errorReport'
import { useErrorText } from '../lib/errorText'
import { RUNNABLE_FIX_IDS } from '../lib/errorCatalog'
import { DATA_DELETING_FIX_IDS, useApplyFix } from '../queries/fixit'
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
  const { t } = useTranslation(['common', 'fixit'])
  const qc = useQueryClient()
  const apply = useApplyFix()
  const [copied, setCopied] = useState(false)
  const [detailsCopied, setDetailsCopied] = useState(false)
  const [confirmFix, setConfirmFix] = useState(false)
  const api = error instanceof ApiError ? error : undefined
  const { message, action, raw } = useErrorText()(error)

  async function runFix(id: string, confirm?: boolean) {
    await apply.mutateAsync(confirm ? { id, confirm } : { id })
    onFixed?.()
  }

  function recheck() {
    void qc
      .invalidateQueries({ queryKey: dockerIntegrationKeys.health })
      .then(() => onFixed?.())
  }

  function copyId(id: string) {
    void copyText(id, () => {
      setCopied(true)
    })
  }

  function copyDetails() {
    void copyText(errorReport(error, t('routeError.detailsHeader')), () => {
      setDetailsCopied(true)
    })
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
        {api?.fix?.command ? (
          <code
            data-testid="api-error-command"
            className="block select-all break-all font-mono text-xs"
          >
            {api.fix.command}
          </code>
        ) : null}
        <QuotaReachedHint error={error} />
        <div className="flex flex-wrap items-center gap-2">
          {api?.fix && RUNNABLE_FIX_IDS.has(api.fix.id) ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={apply.isPending}
              onClick={() => {
                const id = api.fix?.id ?? ''
                if (DATA_DELETING_FIX_IDS.has(id)) setConfirmFix(true)
                else void runFix(id)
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
        <ConfirmDialog
          open={confirmFix}
          onOpenChange={setConfirmFix}
          tone="destructive"
          title={t('confirmDelete.title', { ns: 'fixit' })}
          description={t('confirmDelete.body', { ns: 'fixit' })}
          confirmLabel={t('apply', { ns: 'fixit' })}
          onConfirm={() => {
            setConfirmFix(false)
            void runFix(api?.fix?.id ?? '', true)
          }}
        />
      </AlertDescription>
    </Alert>
  )
}
