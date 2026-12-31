import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { RestoreGlassIcon, UploadGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { engineHasBackups } from '@/lib/databaseCatalog'
import { useBackupTargetsOptional } from '../../../queries/backupTargets'
import { useTriggerBackup } from '../../../queries/backupHistory'
import { databaseListQueryOptions } from '../../../queries/databases'
import { statusText } from '../../../lib/statusText'
import type { DatabaseListEntry } from '../../../types/databaseDetail'

const PROVISION_POLL_MS = 3000

function isStarting(db: DatabaseListEntry): boolean {
  if (db.external || db.suspended || db.sleeping) return false
  return db.provision_state === 'pending' || db.status.variant === 'muted'
}

// Live state of a connected database plus its backup and restore entry points.
export function ConnectedDatabaseActions({
  databaseName,
}: Readonly<{ databaseName: string }>) {
  const { t } = useTranslation('appServices')
  useTranslation('statusText', { useSuspense: false })
  const { data } = useQuery({
    ...databaseListQueryOptions(),
    refetchInterval: (query) => {
      const found = query.state.data?.find((d) => d.name === databaseName)
      return found && isStarting(found) ? PROVISION_POLL_MS : false
    },
  })
  const targets = useBackupTargetsOptional().data ?? []
  const trigger = useTriggerBackup(databaseName)
  const db = data?.find((d) => d.name === databaseName)
  if (!db) return null

  const failed = db.provision_state === 'failed'
  const starting = !failed && isStarting(db)
  const backups = !db.external && engineHasBackups(db.engine)
  // One click only when the target is unambiguous.
  const targetId =
    targets.find((x) => x.id === db.backup_target_id)?.id ??
    (targets.length === 1 ? targets[0]?.id : undefined)

  function backUp(id: string) {
    trigger.mutate(id, {
      onSuccess: () => {
        toast.add({
          title: t('backing.backupStarted', { name: databaseName }),
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({
          title: t('backing.backupFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <div className="space-y-1">
      <div role="status" className="flex flex-wrap items-center gap-2 text-sm">
        <Badge variant={failed ? 'destructive' : db.status.variant}>
          {failed ? t('backing.failed') : statusText(db.status.label)}
        </Badge>
        {starting ? (
          <span className="text-muted-foreground">
            {t('backing.provisioning')}
          </span>
        ) : null}
        {failed && db.provision_reason ? (
          <span className="text-destructive">{db.provision_reason}</span>
        ) : null}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {backups && targetId && !starting && !failed ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={trigger.isPending}
            onClick={() => {
              backUp(targetId)
            }}
          >
            <UploadGlassIcon className="size-5" aria-hidden="true" />
            {t('backing.backUpNow')}
          </Button>
        ) : null}
        <Link
          to="/databases/$name/overview"
          params={{ name: databaseName }}
          className={buttonVariants({ variant: 'ghost', size: 'sm' })}
        >
          {backups ? (
            <RestoreGlassIcon className="size-5" aria-hidden="true" />
          ) : null}
          {backups ? t('backing.backupsRestore') : t('backing.openDatabase')}
        </Link>
      </div>
    </div>
  )
}

// ref: e693434eb627
