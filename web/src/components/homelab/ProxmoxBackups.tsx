import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  useProxmoxBackupNow,
  useProxmoxBackups,
  type ProxmoxGuestBackup,
} from '../../queries/proxmox'
import { formatDateTime } from '@/lib/formatDate'

const VARIANT = {
  ok: 'success',
  stale: 'outline',
  failed: 'destructive',
  missing: 'outline',
} as const

/** Newest backup of every Proxmox guest, with a manual run. */
export function ProxmoxBackups() {
  const { t } = useTranslation('proxmox')
  const backups = useProxmoxBackups(true)
  const run = useProxmoxBackupNow()
  const [target, setTarget] = useState<ProxmoxGuestBackup | null>(null)
  const data = backups.data
  if (backups.error) {
    return (
      <p role="alert" className="text-xs text-tone-danger">
        {backups.error.message}
      </p>
    )
  }
  if (!data) return null
  const storage = target?.storage || data.storages[0]
  const ok = data.guests.filter((g) => g.state === 'ok').length

  return (
    <div className="space-y-1">
      <h3 className="text-sm font-medium">{t('backups')}</h3>
      <p className="text-xs text-muted-foreground">
        {t('backupsOk', { ok, total: data.guests.length })}
        {data.unread?.length
          ? ` ${t('unread', { names: data.unread.join(', ') })}`
          : null}
      </p>
      {run.isSuccess ? (
        <p role="status" className="text-xs text-tone-success">
          {t('backupStarted')}
        </p>
      ) : null}
      <ul className="max-h-72 divide-y divide-border overflow-y-auto text-sm">
        {data.guests.map((g) => (
          <li key={g.vmid} className="flex flex-wrap items-center gap-2 py-1">
            <span className="break-all">{g.name || g.vmid}</span>
            <Badge variant={VARIANT[g.state]}>
              {t(`backupState_${g.state}`)}
            </Badge>
            {g.last_good ? (
              <span className="text-xs text-muted-foreground">
                {formatDateTime(g.last_good)}
              </span>
            ) : null}
            {g.last_error ? (
              <span className="text-xs break-all text-tone-danger">
                {g.last_error}
              </span>
            ) : null}
            <Button
              type="button"
              size="sm"
              variant="outline"
              writeAction
              className="ml-auto"
              disabled={data.storages.length === 0}
              onClick={() => {
                run.reset()
                setTarget(g)
              }}
            >
              {t('backupNow')}
            </Button>
          </li>
        ))}
      </ul>
      {target && storage ? (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) setTarget(null)
          }}
          title={t('backupNow')}
          description={t('backupConfirm', {
            name: target.name || target.vmid,
            storage,
          })}
          confirmLabel={t('backupNow')}
          pending={run.isPending}
          error={run.error?.message ?? null}
          onConfirm={() =>
            run.mutate(
              { vmid: target.vmid, storage },
              { onSuccess: () => setTarget(null) },
            )
          }
        />
      ) : null}
    </div>
  )
}

// ref: 68309434f28a
