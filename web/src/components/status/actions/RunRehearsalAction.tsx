import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useStartRecoveryRehearsal } from '@/queries/controlPlaneDr'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

// A run that missed a target passed every step, so running it again fixes nothing.
export function RunRehearsalAction({ feed }: FixActionProps) {
  const state = feed.params?.state
  const fixable = state === 'failed' || state === 'stale'
  return useAbilities().can('write:sensitive') && fixable ? <Run /> : null
}

function Run() {
  const { t } = useTranslation('statusFix')
  const start = useStartRecoveryRehearsal()
  const refresh = useRefreshFeed()
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={start.isPending || start.isSuccess}
        onClick={() => {
          start.mutate(undefined, { onSuccess: refresh })
        }}
      >
        {t('rehearsal.button')}
      </Button>
      {start.data ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t(start.data.started ? 'rehearsal.started' : 'rehearsal.running')}
        </span>
      ) : null}
      <ActionError error={start.error} />
    </>
  )
}

// ref: bf7ca6b6d707
