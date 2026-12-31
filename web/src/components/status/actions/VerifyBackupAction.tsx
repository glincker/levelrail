import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { useVerifyBackup } from '@/queries/backupVerification'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function VerifyBackupAction({ feed }: FixActionProps) {
  const database = feed.params?.database
  const historyId = feed.params?.history_id
  return useAbilities().can('write:sensitive') && database && historyId ? (
    <Verify database={database} historyId={historyId} />
  ) : null
}

function Verify({
  database,
  historyId,
}: Readonly<{ database: string; historyId: string }>) {
  const { t } = useTranslation('verifyAgain')
  const verify = useVerifyBackup(database, historyId)
  const refresh = useRefreshFeed()
  return (
    <>
      <Button
        size="sm"
        writeAction
        disabled={verify.isPending || verify.isSuccess}
        aria-label={t('label', { name: database })}
        onClick={() => {
          verify.mutate(undefined, {
            onSuccess: () => {
              toast.add({ title: t('started'), type: 'success' })
              refresh()
            },
          })
        }}
      >
        {t('button')}
      </Button>
      <ActionError error={verify.error} />
    </>
  )
}
