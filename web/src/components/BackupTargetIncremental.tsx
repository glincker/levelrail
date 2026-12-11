import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useSetBackupTargetIncremental } from '../queries/backupTargetIncremental'
import type { BackupTarget } from '../types/backupTarget'

export function IncrementalBadge({ target }: { target: BackupTarget }) {
  const { t } = useTranslation('settings')
  return target.incremental_volumes ? (
    <Badge variant="success">{t('backupTargetsPage.incremental.on')}</Badge>
  ) : (
    <Badge variant="muted">{t('backupTargetsPage.incremental.off')}</Badge>
  )
}

export function IncrementalToggleButton({ target }: { target: BackupTarget }) {
  const { t } = useTranslation('settings')
  const setIncremental = useSetBackupTargetIncremental()
  const enabled = !target.incremental_volumes
  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={setIncremental.isPending}
      onClick={() => {
        setIncremental.mutate(
          { id: target.id, enabled },
          {
            onSuccess: () => {
              toast.add({
                title: t(
                  enabled
                    ? 'backupTargetsPage.incremental.enabled'
                    : 'backupTargetsPage.incremental.disabled',
                  { name: target.name },
                ),
                type: 'success',
              })
            },
            onError: (error) => {
              toast.add({ title: error.message, type: 'error' })
            },
          },
        )
      }}
    >
      {t(
        enabled
          ? 'backupTargetsPage.incremental.enable'
          : 'backupTargetsPage.incremental.disable',
      )}
    </Button>
  )
}

// ref: 8057cebde6f4
