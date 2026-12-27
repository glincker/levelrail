import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useAbilities } from '@/hooks/useAbilities'
import { useTriggerComposeDbBackup } from '@/queries/composeDbBackups'
import { useRunMailBackup } from '@/queries/mailBackup'
import { ActionError } from './shared'
import { useRefreshFeed } from './useRefreshFeed'
import type { FixActionProps } from './shared'

export function RunServiceBackupAction({ feed }: FixActionProps) {
  const can = useAbilities().can
  const { source, app, service } = feed.params ?? {}
  if (!app) return null
  if (source === 'mail') {
    return can('root') ? <MailBackup app={app} /> : null
  }
  if (source === 'compose' && service) {
    return can('write:sensitive') ? (
      <ComposeBackup app={app} service={service} />
    ) : null
  }
  return null
}

function MailBackup({ app }: { app: string }) {
  const run = useRunMailBackup(app)
  const refresh = useRefreshFeed()
  return (
    <BackupButton
      name={app}
      run={run}
      onRun={() => {
        run.mutate(undefined, { onSuccess: refresh })
      }}
    />
  )
}

function ComposeBackup({ app, service }: { app: string; service: string }) {
  const run = useTriggerComposeDbBackup(app, service)
  const refresh = useRefreshFeed()
  return (
    <BackupButton
      name={`${app}/${service}`}
      run={run}
      onRun={() => {
        // An empty target makes the server use the schedule's own.
        run.mutate({ target_id: '' }, { onSuccess: refresh })
      }}
    />
  )
}

function BackupButton({
  name,
  run,
  onRun,
}: {
  name: string
  run: { isPending: boolean; isSuccess: boolean; error: Error | null }
  onRun: () => void
}) {
  const { t } = useTranslation('statusFix')
  return (
    <>
      <Button
        size="sm"
        disabled={run.isPending || run.isSuccess}
        aria-label={t('backup.label', { name })}
        onClick={onRun}
      >
        {t('backup.button')}
      </Button>
      {run.isSuccess ? (
        <span role="status" className="text-xs text-muted-foreground">
          {t('backup.started')}
        </span>
      ) : null}
      <ActionError error={run.error} />
    </>
  )
}

// ref: 3407cef0410a
