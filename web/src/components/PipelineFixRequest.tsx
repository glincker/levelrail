import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useProposePipelineFix } from '../queries/pipelineUx'
import type { PipelineRun } from '../types/pipelines'

// Assembles the failing step output, definition and commit for an agent and copies it.
export function PipelineFixRequest({
  app,
  run,
}: {
  app: string
  run: PipelineRun
}) {
  const { t } = useTranslation('pipelines')
  const propose = useProposePipelineFix(app, run.id)
  if (run.status !== 'failed') {
    return null
  }
  const copy = async (req: unknown) => {
    try {
      await navigator.clipboard.writeText(JSON.stringify(req, null, 2))
      toast.add({ title: t('fixes.request.copied'), type: 'success' })
    } catch {
      toast.add({ title: t('fixes.request.copyFailed'), type: 'error' })
    }
  }
  const onClick = () =>
    propose.mutate(undefined, {
      onSuccess: (req) => void copy(req),
      onError: (e) => toast.add({ title: e.message, type: 'error' }),
    })
  return (
    <div>
      <Button
        size="sm"
        variant="outline"
        disabled={propose.isPending}
        onClick={onClick}
      >
        {t('fixes.request.button')}
      </Button>
    </div>
  )
}

// ref: 58f7906bd905
