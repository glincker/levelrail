import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CirclePlusGlassIcon, DatabaseGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { useCloudflareCan } from '../../../queries/cloudflareGrants'
import {
  isMissingGrant,
  isR2Unavailable,
  useR2Buckets,
  type R2Bucket,
  type R2Source,
} from '../../../queries/cloudflareR2'
import type { CloudflareTabProps } from '../tabRegistry'
import { BackupTargetSheet } from '../r2/BackupTargetSheet'
import { StorageDestinationDialog } from '../r2/StorageDestinationDialog'
import { BucketCard } from '../r2/BucketCard'
import { CreateBucketSheet } from '../r2/CreateBucketSheet'
import { DeleteBucketSheet } from '../r2/DeleteBucketSheet'
import { PublicSheet } from '../r2/PublicSheet'

type Modal =
  | { kind: 'none' }
  | { kind: 'create' }
  | { kind: 'public'; bucket: R2Bucket }
  | { kind: 'backup'; bucket: R2Bucket }
  | { kind: 'storage'; bucket: R2Bucket }
  | { kind: 'delete'; bucket: R2Bucket }

const SOURCE_KEY = {
  unavailable: 'r2.source.unavailable',
  forbidden: 'r2.source.forbidden',
  not_connected: 'r2.source.notConnected',
} as const satisfies Record<Exclude<R2Source, 'ok'>, string>

const R2_WRITE = 'cloudflare.r2.write'
const R2_SCOPE = 'account/area:r2'

export default function R2Tab({ canWrite }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const buckets = useR2Buckets()
  const hasGrant = useCloudflareCan(R2_WRITE, R2_SCOPE)
  const [backupHidden, setBackupHidden] = useState(false)
  const [modal, setModal] = useState<Modal>({ kind: 'none' })
  const close = () => setModal({ kind: 'none' })
  if (buckets.isPending) return <TableSkeleton columnCount={3} />
  if (buckets.isError) {
    if (isR2Unavailable(buckets.error))
      return (
        <EmptyState
          icon={<DatabaseGlassIcon className="size-6" />}
          title={t('r2.unavailable')}
          description={t('r2.unavailableBody')}
        />
      )
    return (
      <p className="text-sm text-muted-foreground">
        {isMissingGrant(buckets.error) ? t('r2.noAccess') : t('r2.loadError')}
      </p>
    )
  }
  const { buckets: list, sources } = buckets.data
  const source = sources.cloudflare
  const writable = canWrite && hasGrant
  const reason = canWrite ? t('r2.needsGrant') : t('r2.readOnly')
  const maxBytes = Math.max(0, ...list.map((b) => b.bytes ?? 0))
  const maxObjects = Math.max(0, ...list.map((b) => b.objects ?? 0))
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm text-muted-foreground">
          {source === 'ok'
            ? t('r2.summary', { count: list.length })
            : t(SOURCE_KEY[source])}
        </p>
        <div className="flex items-center gap-2">
          {writable ? null : (
            <span className="text-xs text-muted-foreground">{reason}</span>
          )}
          <Button
            type="button"
            size="sm"
            disabled={!writable}
            onClick={() => setModal({ kind: 'create' })}
          >
            <CirclePlusGlassIcon />
            {t('r2.add')}
          </Button>
        </div>
      </div>
      {list.length === 0 ? (
        source === 'ok' ? (
          <EmptyState
            icon={<DatabaseGlassIcon className="size-6" />}
            title={t('r2.empty')}
            description={t('r2.emptyBody')}
          />
        ) : null
      ) : (
        <ul aria-label={t('tabs.r2')} className="grid gap-2">
          {list.map((b) => (
            <BucketCard
              key={b.name}
              bucket={b}
              maxBytes={maxBytes}
              maxObjects={maxObjects}
              canWrite={writable}
              canBackup={!backupHidden}
              writeReason={reason}
              onPublic={() => setModal({ kind: 'public', bucket: b })}
              onBackup={() => setModal({ kind: 'backup', bucket: b })}
              onStorage={() => setModal({ kind: 'storage', bucket: b })}
              onDelete={() => setModal({ kind: 'delete', bucket: b })}
            />
          ))}
        </ul>
      )}
      {modal.kind === 'create' ? <CreateBucketSheet onClose={close} /> : null}
      {modal.kind === 'public' ? (
        <PublicSheet bucket={modal.bucket} onClose={close} />
      ) : null}
      {modal.kind === 'backup' ? (
        <BackupTargetSheet
          bucket={modal.bucket}
          onClose={close}
          onHidden={() => setBackupHidden(true)}
        />
      ) : null}
      {modal.kind === 'storage' ? (
        <StorageDestinationDialog
          bucket={modal.bucket}
          onClose={close}
          onHidden={() => setBackupHidden(true)}
        />
      ) : null}
      {modal.kind === 'delete' ? (
        <DeleteBucketSheet bucket={modal.bucket} onClose={close} />
      ) : null}
    </div>
  )
}

// ref: a44f13dae395
