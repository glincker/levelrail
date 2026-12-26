import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { BackupNowButton } from '@/components/status/actions/RunOverdueBackupAction'
import { runTaskAction } from '@/lib/rowRuns'
import { useAlertRules } from '@/queries/alerts'

/** The inbox entry only carries the rule id, so the rule says what to run. */
export function AlertRuleRunButton({
  run,
  app,
  ruleId,
}: Readonly<{
  run: 'backupDatabase' | 'runTask'
  app: string
  ruleId: string
}>) {
  const rule = useAlertRules(app).data?.find((r) => r.id === ruleId)
  if (run === 'backupDatabase') {
    return rule?.backup_database_name ? (
      <BackupNowButton database={rule.backup_database_name} />
    ) : null
  }
  return rule?.scheduled_task_id ? (
    <RunTaskConfirm app={app} taskId={rule.scheduled_task_id} />
  ) : null
}

function RunTaskConfirm({
  app,
  taskId,
}: Readonly<{ app: string; taskId: string }>) {
  const { t } = useTranslation('fixBackups')
  const { t: tRun } = useTranslation('dashboard')
  const queryClient = useQueryClient()
  const [asking, setAsking] = useState(false)
  return (
    <>
      <Button
        type="button"
        size="sm"
        className="max-sm:min-h-8"
        aria-label={t('task.label', { name: app })}
        onClick={() => {
          setAsking(true)
        }}
      >
        {t('task.button')}
      </Button>
      <ConfirmDialog
        open={asking}
        onOpenChange={setAsking}
        title={t('task.confirmTitle')}
        description={t('task.confirmBody', { name: app })}
        confirmLabel={t('task.confirm')}
        onConfirm={() => {
          setAsking(false)
          void runTaskAction(app, taskId, queryClient, tRun)
        }}
      />
    </>
  )
}

// ref: 4b39f6d1e170
