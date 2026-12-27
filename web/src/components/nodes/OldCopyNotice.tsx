import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useNodeListOptional } from '../../queries/nodes'
import { usePlacement } from '../../queries/nodeMoves'
import {
  isOwnedVolume,
  useDeleteSystemVolume,
  useSystemVolumes,
  type SystemVolume,
} from '../../queries/systemVolumes'
import type { NodeMove } from '../../types/nodeMoves'
import { LOCAL_NODE_ID } from './localNodeRow'

// Remote sources keep the command in the move steps: only the main server's volumes can be removed here.
export function OldCopyNotice({ move }: { move: NodeMove }) {
  if (move.status !== 'succeeded' || !move.stateful) return null
  return <OldCopies move={move} />
}

function OldCopies({ move }: { move: NodeMove }) {
  const isRoot = useIsRoot()
  const nodes = useNodeListOptional()
  const placement = usePlacement(move.kind, move.resource)
  const volumes = useSystemVolumes()
  const localId = nodes.data?.find((n) => n.is_local)?.id
  const isMain = (id: string) =>
    id === '' || id === LOCAL_NODE_ID || id === localId

  // A resource moved back since then uses these volumes again, and unknown placement counts as that.
  if (!isRoot || !isMain(move.from_node_id)) return null
  if (!placement.data || isMain(placement.data.node_id)) return null
  const kept = (volumes.data ?? []).filter((v) => move.volumes.includes(v.name))
  if (kept.length === 0) return null
  return (
    <ul className="space-y-2">
      {kept.map((v) => (
        <OldCopyRow key={v.name} volume={v} move={move} />
      ))}
    </ul>
  )
}

function OldCopyRow({
  volume,
  move,
}: {
  volume: SystemVolume
  move: NodeMove
}) {
  const { t } = useTranslation('nodeMove')
  const [open, setOpen] = useState(false)
  const remove = useDeleteSystemVolume()
  const name = volume.name
  const resource = move.resource
  const blocked = volume.mounted
    ? t('oldCopy.mounted')
    : volume.protected
      ? t('oldCopy.protected')
      : null
  return (
    <li className="space-y-1.5 rounded-md bg-muted/50 p-2.5 text-xs">
      <p className="break-words text-muted-foreground">
        {t('oldCopy.kept', { name })}
      </p>
      {blocked ? <p className="text-muted-foreground">{blocked}</p> : null}
      <Button
        type="button"
        size="sm"
        variant="outline"
        writeAction
        disabled={blocked !== null}
        onClick={() => {
          remove.reset()
          setOpen(true)
        }}
      >
        {t('oldCopy.remove')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('oldCopy.confirmTitle', { name })}
        consequences={[
          t('oldCopy.lost', { name, resource }),
          t('oldCopy.stays', { resource }),
        ]}
        confirmLabel={t('oldCopy.remove')}
        pendingLabel={t('oldCopy.removing')}
        tone="destructive"
        requireTyped={name}
        pending={remove.isPending}
        error={remove.error?.message}
        onConfirm={() => {
          remove.mutate(
            { name, force: isOwnedVolume(volume), moveId: move.id },
            {
              onSuccess: () => {
                setOpen(false)
                toast.add({
                  title: t('oldCopy.removed', { name }),
                  type: 'success',
                })
              },
            },
          )
        }}
      />
    </li>
  )
}

// ref: cfe4b30ee0a5
