import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useApplyPending, usePendingChanges } from '@/queries/appTimeline'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RestartPendingAction({ feed }: FixActionProps) {
  const app = feed.params?.app ?? feed.subject
  return useAbilities().can('deploy') && app !== '' ? (
    <Restart app={app} />
  ) : null
}

function Restart({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('statusFix')
  const pending = usePendingChanges(app)
  const apply = useApplyPending(app)
  const refresh = useRefreshFeed()
  return (
    <>
      {pending.data?.pending && !apply.isSuccess ? (
        <Button
          size="sm"
          writeAction
          disabled={apply.isPending}
          aria-label={t('restartPending.label', { name: app })}
          onClick={() => {
            apply.mutate(undefined, { onSuccess: refresh })
          }}
        >
          {t('restartPending.button')}
        </Button>
      ) : null}
      {apply.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('restartPending.started')}
        </span>
      ) : null}
      <ActionError error={apply.error ?? pending.error} />
    </>
  )
}

// ref: f2173624b277
