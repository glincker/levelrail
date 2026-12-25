import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useTriggerBackup } from '../../queries/backupHistory'
import {
  useRestartDatabase,
  useStartDatabase,
  useStopDatabase,
} from '../../queries/databases'
import { StopDatabaseConfirm } from './DatabaseActionBar'
import {
  useClearActionParam,
  type DatabasePaletteAction,
} from '../../lib/paletteAction'
import { engineHasBackups } from '@/lib/databaseCatalog'
import type { DatabaseResource } from '../../types/databaseDetail'

/** Opens the page's own confirm step for a ?action= link from the command palette. */
export function DatabasePaletteActions({
  database,
  action,
}: {
  database: DatabaseResource
  action: DatabasePaletteAction | undefined
}) {
  const { t } = useTranslation('databases')
  const clear = useClearActionParam()
  const [active, setActive] = useState<DatabasePaletteAction | null>(null)
  const backup = useTriggerBackup(database.name)
  const restart = useRestartDatabase()
  const start = useStartDatabase()
  const stop = useStopDatabase()
  const name = database.name
  const suspended = Boolean(database.suspended)
  const targetId = database.backup_target_id
  const canBackUp =
    !suspended && engineHasBackups(database.engine) && Boolean(targetId)
  const wrongState =
    (action === 'start' && !suspended) ||
    ((action === 'stop' || action === 'restart') && suspended)

  const [handled, setHandled] = useState<DatabasePaletteAction>()
  if (action !== handled) {
    setHandled(action)
    const allowed =
      action === 'backup' ? canBackUp : !wrongState && !database.provision_state
    if (action && allowed) setActive(action)
  }

  useEffect(() => {
    if (!action) return
    if (wrongState) {
      toast.add({
        title: t(
          suspended
            ? 'detail.paletteAlreadyStopped'
            : 'detail.paletteAlreadyRunning',
          { name },
        ),
        type: 'info',
      })
    }
    clear()
  }, [action, wrongState, suspended, name, clear, t])

  const close = () => {
    setActive(null)
  }
  const done = (message: string) => ({
    onSuccess: () => {
      toast.add({ title: message, type: 'success' })
      close()
    },
    onError: (error: Error) => {
      toast.add({ title: error.message, type: 'error' })
    },
  })

  if (active === 'stop') {
    return (
      <StopDatabaseConfirm
        name={name}
        onOpenChange={(open) => !open && close()}
        onConfirm={() => {
          close()
          stop.mutate(name, done(t('detail.stopToast', { name })))
        }}
      />
    )
  }
  if (active === 'restart' || active === 'start') {
    const starting = active === 'start'
    return (
      <ConfirmDialog
        open
        onOpenChange={(open) => !open && close()}
        title={t(starting ? 'detail.startTitle' : 'detail.restartTitle', {
          name,
        })}
        description={t(
          starting ? 'detail.startDescription' : 'detail.restartDescription',
        )}
        confirmLabel={t(starting ? 'detail.start' : 'detail.restart')}
        pending={starting ? start.isPending : restart.isPending}
        onConfirm={() => {
          if (starting) {
            start.mutate(name, done(t('detail.startToast', { name })))
          } else {
            restart.mutate(name, done(t('detail.restarted', { name })))
          }
        }}
      />
    )
  }

  return (
    <ConfirmDialog
      open={active === 'backup'}
      onOpenChange={(open) => !open && close()}
      title={t('detail.backupConfirmTitle', { name })}
      description={t('detail.backupConfirmDescription')}
      consequences={[t('detail.backupConfirmConsequence')]}
      confirmLabel={t('detail.backupNow')}
      pendingLabel={t('detail.backupStarting')}
      pending={backup.isPending}
      onConfirm={() => {
        if (!targetId) return
        backup.mutate(targetId, done(t('detail.backupStarted', { name })))
      }}
    />
  )
}
