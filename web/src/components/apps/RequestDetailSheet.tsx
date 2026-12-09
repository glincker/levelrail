import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { RoleGate } from '@/components/ui/RoleGate'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { ApiErrorAlert } from '../ApiErrorAlert'
import {
  useCapturedRequest,
  useReplayRequest,
} from '../../queries/requestCapture'
import type { CapturedSummary, ReplayResult } from '../../types/requestCapture'
import { visibleText } from '../../lib/visibleText'
import { CapturedMessageView } from './CapturedMessageView'
import { RequestStatusBadge } from './RequestStatusBadge'

function DetailBody({
  app,
  summary,
}: {
  app: string
  summary: CapturedSummary
}) {
  const { t } = useTranslation('requestInspector')
  const detail = useCapturedRequest(app, summary.id)
  const [result, setResult] = useState<ReplayResult | null>(null)
  const replay = useReplayRequest(app, summary.id, setResult)
  const [confirming, setConfirming] = useState(false)
  const target = `${summary.method} ${visibleText(summary.host + summary.path)}`

  return (
    <div className="space-y-4 px-4 pb-4">
      <div className="flex flex-wrap items-center gap-2">
        <RequestStatusBadge status={summary.status} />
        <span className="text-xs text-muted-foreground tabular-nums">
          {t('ms', { value: Math.round(summary.duration_ms) })}
        </span>
        <RoleGate ability="write:sensitive">
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="ml-auto"
            writeAction
            disabled={!summary.replayable || replay.isPending}
            onClick={() => {
              replay.reset()
              setResult(null)
              setConfirming(true)
            }}
          >
            <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
            {t('replay.button')}
          </Button>
        </RoleGate>
      </div>
      {replay.error ? (
        <Alert variant="danger">
          <AlertDescription>{replay.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {!summary.replayable ? (
        <p className="text-xs text-muted-foreground">
          {t('replay.unavailable')}
        </p>
      ) : null}
      {summary.query ? (
        <p className="break-all font-mono text-xs">
          ?{visibleText(summary.query)}
        </p>
      ) : null}

      {result ? (
        <section
          aria-label={t('replay.result')}
          role="status"
          className="space-y-2 rounded-md border p-2"
        >
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-sm font-medium">{t('replay.result')}</h3>
            <RequestStatusBadge status={result.status} />
            <span className="text-xs text-muted-foreground tabular-nums">
              {t('ms', { value: Math.round(result.duration_ms) })}
            </span>
          </div>
          {result.omitted_headers?.length ? (
            <p className="text-sm text-muted-foreground">
              {t('replay.omitted', {
                headers: result.omitted_headers.join(', '),
              })}
            </p>
          ) : null}
          <CapturedMessageView
            message={result}
            truncated={result.body_truncated}
          />
        </section>
      ) : null}

      {detail.isPending ? (
        <div role="status" aria-label={t('detail.loading')}>
          <Skeleton className="h-32 w-full" />
        </div>
      ) : detail.error ? (
        <ApiErrorAlert error={detail.error} />
      ) : (
        <CapturedMessageView
          message={detail.data}
          truncated={detail.data.body_truncated}
        />
      )}

      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('replay.title')}
        description={<span className="block break-all">{target}</span>}
        consequences={[t('replay.real'), t('replay.sideEffects')]}
        confirmLabel={t('replay.confirm')}
        pendingLabel={t('replay.pending')}
        tone="destructive"
        pending={replay.isPending}
        onConfirm={() => {
          replay.mutate(undefined, {
            onSettled: () => {
              setConfirming(false)
            },
          })
        }}
      />
    </div>
  )
}

/** Drawer for one captured request; its body is fetched only while open. */
export function RequestDetailSheet({
  app,
  summary,
  onClose,
}: {
  app: string
  summary: CapturedSummary | null
  onClose: () => void
}) {
  const { t } = useTranslation('requestInspector')
  return (
    <Sheet
      open={summary !== null}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <SheetContent className="overflow-y-auto">
        {summary ? (
          <>
            <SheetHeader>
              <SheetTitle className="break-all font-mono text-sm">
                {summary.method} {visibleText(summary.path)}
              </SheetTitle>
              <SheetDescription className="break-all">
                {visibleText(summary.host)} · {t('detail.masked')}
              </SheetDescription>
            </SheetHeader>
            <DetailBody key={summary.id} app={app} summary={summary} />
          </>
        ) : null}
      </SheetContent>
    </Sheet>
  )
}

// ref: 48f25b2a9075
