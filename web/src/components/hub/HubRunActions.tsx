import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon, SquareGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { hubRunControls } from '../../lib/hubView'
import type { HubRun } from '../../queries/hub'
import {
  hubCancelPath,
  useCancelHubWork,
  useRetryHubRun,
} from '../../queries/hubQueue'
import { HubLogsLink } from './HubLogsLink'

export function HubRunActions({ run }: Readonly<{ run: HubRun }>) {
  const { t } = useTranslation('hub')
  const cancel = useCancelHubWork()
  const retry = useRetryHubRun()
  const [confirming, setConfirming] = useState(false)
  const controls = hubRunControls(run.status)

  const doRetry = () => {
    retry.mutate(
      { run, missingMessage: t('actions.retryTooOld') },
      {
        onSuccess: ({ pendingApproval }) =>
          toast.add({
            title: t(
              pendingApproval ? 'actions.retryPending' : 'actions.retryStarted',
              { app: run.app },
            ),
            type: 'success',
          }),
        onError: (e) => toast.add({ title: e.message, type: 'error' }),
      },
    )
  }

  return (
    <span className="flex items-center gap-1">
      <HubLogsLink
        app={run.app}
        deployId={run.kind === 'deploy' ? run.id : undefined}
        runId={run.kind === 'pipeline' ? run.id : undefined}
      />
      {controls.retry ? (
        <Button
          type="button"
          variant="outline"
          size="xs"
          writeAction
          disabled={retry.isPending}
          onClick={doRetry}
        >
          <RotateCwGlassIcon size="1.2em" aria-hidden="true" />
          {t('retry')}
          <span className="sr-only">{run.app}</span>
        </Button>
      ) : null}
      {controls.cancel ? (
        <Button
          type="button"
          variant="outline"
          size="xs"
          writeAction
          onClick={() => {
            cancel.reset()
            setConfirming(true)
          }}
        >
          <SquareGlassIcon size="1.2em" aria-hidden="true" />
          {t('queue.cancel')}
          <span className="sr-only">{run.app}</span>
        </Button>
      ) : null}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        tone="destructive"
        title={t('queue.confirm.title', { app: run.app })}
        description={t(
          run.kind === 'deploy'
            ? 'queue.confirm.deploy'
            : 'queue.confirm.pipeline',
        )}
        confirmLabel={t('queue.confirm.confirm')}
        cancelLabel={t('queue.confirm.keep')}
        pending={cancel.isPending}
        error={cancel.error?.message ?? null}
        onConfirm={() => {
          cancel.mutate(hubCancelPath(run), {
            onSuccess: () => {
              setConfirming(false)
            },
          })
        }}
      />
    </span>
  )
}

// ref: 5609f1de493a
