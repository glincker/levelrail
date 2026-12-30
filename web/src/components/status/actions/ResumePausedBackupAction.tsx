import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useApiMutation } from '@/queries/useApiMutation'
import { postSchedulePaused } from '@/queries/backupSchedulePause'
import { ActionError } from './shared'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

function schedulePath(p: Record<string, string>): string | null {
  const enc = encodeURIComponent
  if (p.source === 'database' && p.database) {
    return `/api/v1/databases/${enc(p.database)}/backup-schedule`
  }
  if (p.source === 'volume' && p.app && p.volume) {
    return `/api/v1/apps/${enc(p.app)}/volumes/${enc(p.volume)}/backup-schedule`
  }
  if (p.source === 'compose' && p.app && p.service) {
    return `/api/v1/apps/${enc(p.app)}/compose-db-services/${enc(p.service)}/backup-schedule`
  }
  return null
}

export function ResumePausedBackupAction({ feed }: FixActionProps) {
  const path = feed.params ? schedulePath(feed.params) : null
  if (!path) return null
  return <Resume path={path} name={feed.subject} />
}

function Resume({ path, name }: { path: string; name: string }) {
  const { t } = useTranslation('statusFix')
  const resume = useApiMutation<void, void>({
    meta: { errorToast: false },
    fn: () => postSchedulePaused(path, false),
    invalidate: [],
  })
  const refresh = useRefreshFeed()
  return (
    <>
      <Button
        size="sm"
        disabled={resume.isPending || resume.isSuccess}
        aria-label={t('pausedBackup.label', { name })}
        onClick={() => {
          resume.mutate(undefined, { onSuccess: refresh })
        }}
      >
        {t('pausedBackup.button')}
      </Button>
      <ActionError error={resume.error} />
    </>
  )
}

// ref: f02fea724446
