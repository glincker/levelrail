import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon, SquareGlassIcon } from '@thesvg/ui-react'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { StatusPill } from '@/components/kit'
import { hubJobActions, isLive, statusTone } from '../../lib/hubView'
import {
  useCancelPipelineJob,
  useRetryPipelineJob,
} from '../../queries/pipelineRunActions'
import type { HubRun } from '../../queries/hub'
import { PipelineActionButton } from '../PipelineActionButton'

// Per-job retry and cancel for one pipeline run, with the same rules and reasons as the run view.
export function HubJobActions({ run }: Readonly<{ run: HubRun }>) {
  const { t } = useTranslation(['hub', 'pipelines'])
  const retry = useRetryPipelineJob(run.app, run.id)
  const cancel = useCancelPipelineJob(run.app, run.id)
  const [confirming, setConfirming] = useState<string | null>(null)
  const onError = (e: Error) => toast.add({ title: e.message, type: 'error' })
  const stages = run.stages ?? []

  return (
    <>
      <ul
        aria-label={t('hub:jobs.label', { app: run.app })}
        className="basis-full divide-y divide-border rounded-md border border-border bg-muted/30 text-sm"
      >
        {stages.map((s) => {
          const actions = hubJobActions(run, s)
          if (!actions) return null
          return (
            <li
              key={s.key}
              data-testid="hub-job"
              className="flex flex-wrap items-center gap-x-2 gap-y-1 px-3 py-1.5"
            >
              <span className="font-medium">{s.key}</span>
              <StatusPill
                size="sm"
                tone={statusTone(s.status)}
                live={isLive(s.status)}
                label={t(`hub:status.${s.status}`, { defaultValue: s.status })}
              />
              <span className="ml-auto flex gap-1.5">
                <PipelineActionButton
                  variant="outline"
                  size="sm"
                  state={actions.retry}
                  pending={retry.isPending}
                  onClick={() => retry.mutate(s.key, { onError })}
                >
                  <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
                  {t('pipelines:runView.retryJob')}
                  <span className="sr-only">{s.key}</span>
                </PipelineActionButton>
                <PipelineActionButton
                  variant="outline"
                  size="sm"
                  state={actions.cancel}
                  onClick={() => setConfirming(s.key)}
                >
                  <SquareGlassIcon size="1.4em" aria-hidden="true" />
                  {t('pipelines:runView.cancelJob')}
                  <span className="sr-only">{s.key}</span>
                </PipelineActionButton>
              </span>
            </li>
          )
        })}
      </ul>
      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(open) => {
          if (!open) setConfirming(null)
        }}
        tone="destructive"
        title={t('pipelines:runView.cancelConfirmTitle', {
          job: confirming ?? '',
        })}
        description={t('pipelines:runView.cancelConfirmBody')}
        confirmLabel={t('pipelines:runView.cancelJob')}
        pending={cancel.isPending}
        onConfirm={() => {
          if (!confirming) return
          cancel.mutate(confirming, {
            onError,
            onSettled: () => setConfirming(null),
          })
        }}
      />
    </>
  )
}
