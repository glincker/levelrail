import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useDrillControlPlaneBackup } from '../queries/controlPlaneBackups'

// Proves the newest local backup can be restored, without touching live data.
export function ControlPlaneDrillButton() {
  const { t } = useTranslation('settings')
  const drill = useDrillControlPlaneBackup()
  return (
    <Button
      variant="outline"
      size="sm"
      disabled={drill.isPending}
      onClick={() => {
        drill.mutate(undefined, {
          onSuccess: (r) => {
            toast.add(
              r.status === 'pass'
                ? { title: t('cpBackupStatus.drillPass'), type: 'success' }
                : { title: t('cpBackupStatus.drillFail'), type: 'error' },
            )
          },
          onError: (e) => {
            toast.add({
              title: t('cpBackupStatus.drillError'),
              description: e.message,
              type: 'error',
            })
          },
        })
      }}
    >
      {drill.isPending
        ? t('cpBackupStatus.drilling')
        : t('cpBackupStatus.drill')}
    </Button>
  )
}
