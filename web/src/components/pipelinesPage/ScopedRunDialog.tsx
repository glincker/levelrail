import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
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
    <Dialog open onOpenChange={(open) => (open ? undefined : onClose())}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{t('run.title', { name: pipeline.name })}</DialogTitle>
        </DialogHeader>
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
        <DialogFooter>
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
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// ref: fbbb9f844d0c
