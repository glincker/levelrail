import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useRunPipelineSync } from '@/queries/pipelines'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function SyncPipelineAction({ feed }: FixActionProps) {
  const app = feed.params?.app ?? feed.subject
  return useAbilities().can('write') ? <Sync app={app} /> : null
}

function Sync({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('statusFix')
  const sync = useRunPipelineSync(app)
  const done = useRefreshFeed()

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={sync.isPending}
        aria-label={t('pipelineSync.label', { name: app })}
        onClick={() => {
          sync.mutate(undefined, { onSuccess: done })
        }}
      >
        {t('pipelineSync.button')}
      </Button>
      <ActionError error={sync.error} />
    </>
  )
}

// ref: 30ffd71d1c85
