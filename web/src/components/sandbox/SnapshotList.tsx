import { lazy, Suspense, useState } from 'react'
import { PlusGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { formatBytes } from '@/lib/format'
import { formatDateTime } from '@/lib/formatDate'
import {
  useDeleteSnapshot,
  useInstaboxBoxes,
  useInstaboxSnapshots,
  type InstaboxBox,
  type InstaboxSnapshot,
} from '../../queries/instabox'
import { BoxStateBadge } from './SandboxBadge'

const CopyBoxDialog = lazy(() => import('./CopyBoxDialog'))

/** The account's snapshots. Hidden until there is one to show. */
export function SnapshotList({
  account,
  canWrite,
  onMade,
}: {
  account: string
  canWrite: boolean
  onMade: (box: InstaboxBox) => void
}) {
  const t = useUntypedNamespaceT('instabox')
  const list = useInstaboxSnapshots(account)
  const remove = useDeleteSnapshot(account)
  const boxes = useInstaboxBoxes(account)
  const [source, setSource] = useState<{
    snapshot: InstaboxSnapshot
    confirm: boolean
  } | null>(null)
  const [asking, setAsking] = useState<InstaboxSnapshot | null>(null)
  const [doomed, setDoomed] = useState<InstaboxSnapshot | null>(null)
  const snapshots = list.data ?? []
  // Ask first unless the source box is listed as one of ours.
  const start = (snapshot: InstaboxSnapshot) => {
    const ours = boxes.data?.boxes.some(
      (b) => b.id === snapshot.source_box_id && b.managed,
    )
    if (ours) setSource({ snapshot, confirm: false })
    else setAsking(snapshot)
  }
  const closeDelete = () => {
    setDoomed(null)
    remove.reset()
  }

  if (!list.isError && snapshots.length === 0) return null
  return (
    <div className="mt-4 space-y-2">
      <h2 className="text-sm font-semibold">{t('snapshots.title')}</h2>
      {list.isError ? (
        <div role="alert" className="space-y-2 text-sm">
          <p className="break-words text-destructive">
            {t('snapshots.loadError', { error: list.error.message })}
          </p>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void list.refetch()}
          >
            {t('retry')}
          </Button>
        </div>
      ) : null}
      <ul aria-label={t('snapshots.title')} className="space-y-2">
        {snapshots.map((snapshot) => (
          <li
            key={snapshot.id}
            className="space-y-2 rounded-element border border-border p-3 text-sm"
          >
            <p className="font-medium break-words">{snapshot.name}</p>
            <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground tabular-nums">
              {snapshot.status ? (
                <BoxStateBadge state={snapshot.status} />
              ) : null}
              {snapshot.created_at ? (
                <span>{formatDateTime(snapshot.created_at)}</span>
              ) : null}
              <span>
                {formatBytes(
                  snapshot.root_size_bytes + snapshot.data_size_bytes,
                )}
              </span>
            </p>
            <div className="flex flex-wrap gap-2">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={!canWrite || snapshot.status === 'pending'}
                onClick={() => {
                  start(snapshot)
                }}
              >
                <PlusGlassIcon aria-hidden="true" />
                {t('snapshots.newBox')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={!canWrite}
                aria-label={t('snapshots.deleteLabel', { name: snapshot.name })}
                onClick={() => {
                  setDoomed(snapshot)
                }}
              >
                <TrashGlassIcon aria-hidden="true" />
                {t('snapshots.delete')}
              </Button>
            </div>
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={doomed !== null}
        onOpenChange={(open) => {
          if (!open) closeDelete()
        }}
        tone="destructive"
        title={t('snapshots.deleteTitle')}
        consequences={
          doomed
            ? [t('snapshots.which', { name: doomed.name }), t('snapshots.kept')]
            : []
        }
        confirmLabel={t('snapshots.deleteConfirm')}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          if (doomed) remove.mutate(doomed.id, { onSuccess: closeDelete })
        }}
      />
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => {
          if (!open) setAsking(null)
        }}
        tone="destructive"
        title={t('snapshots.elsewhereTitle')}
        consequences={
          asking
            ? [
                t('snapshots.which', { name: asking.name }),
                t('snapshots.elsewhere'),
              ]
            : []
        }
        confirmLabel={t('snapshots.newBox')}
        onConfirm={() => {
          if (asking) setSource({ snapshot: asking, confirm: true })
          setAsking(null)
        }}
      />
      <Suspense fallback={null}>
        {source ? (
          <CopyBoxDialog
            account={account}
            source={{ mode: 'restore', ...source }}
            onMade={onMade}
            onClose={() => {
              setSource(null)
            }}
          />
        ) : null}
      </Suspense>
    </div>
  )
}

// ref: 440808ad46bf
