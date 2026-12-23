import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { initialParamValues } from '../../lib/pipelineParams'
import {
  useStartScopedRun,
  type OwnedPipeline,
} from '../../queries/scopedPipelines'
import { PipelineParamFields } from '../PipelineParamFields'

export function ScopedRunDialog({
  owned,
  onClose,
  onStarted,
}: {
  owned: OwnedPipeline
  onClose: () => void
  onStarted: (runId: string) => void
}) {
  const { t } = useTranslation('pipelines')
  const { owner, pipeline } = owned
  const params = pipeline.parameters ?? []
  const [values, setValues] = useState(() => initialParamValues(params))
  const start = useStartScopedRun()

  return (
    <ModalShell
      open={true}
      onOpenChange={(open) => (open ? undefined : onClose())}
      size="sm"
      title={t('run.title', { name: pipeline.name })}
      focusBody
    >
      <div className="grid gap-4">
        <PipelineParamFields
          params={params}
          values={values}
          onChange={(name, value) =>
            setValues((prev) => ({ ...prev, [name]: value }))
          }
        />
        {start.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{start.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('run.cancel')}
          </Button>
          <Button
            type="button"
            disabled={start.isPending}
            onClick={() =>
              start.mutate(
                { owner, name: pipeline.name, req: { inputs: values } },
                { onSuccess: (run) => onStarted(run.id) },
              )
            }
          >
            {start.isPending ? t('run.starting') : t('run.start')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: fbbb9f844d0c
