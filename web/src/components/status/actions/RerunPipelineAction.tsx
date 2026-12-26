import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useRerunPipelineRun } from '@/queries/pipelines'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

export function RerunPipelineAction({ feed }: FixActionProps) {
  const { t } = useTranslation('statusFix')
  const app = feed.params?.name ?? ''
  const runId = feed.params?.runId ?? ''
  const rerun = useRerunPipelineRun(app)
  const refresh = useRefreshFeed()
  const allowed = useAbilities().can('deploy') && app !== '' && runId !== ''
  if (!allowed) return null
  return (
    <>
      <Button
        size="sm"
        disabled={rerun.isPending || rerun.isSuccess}
        aria-label={t('pipeline.label', { name: feed.params?.pipeline ?? app })}
        onClick={() => {
          rerun.mutate(runId, { onSuccess: refresh })
        }}
      >
        {t('pipeline.button')}
      </Button>
      {rerun.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('pipeline.started')}
        </span>
      ) : null}
      <ActionError error={rerun.error} />
    </>
  )
}

// ref: 4512e3e49703
