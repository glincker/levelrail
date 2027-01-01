import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useDeleteNode, useNode } from '../queries/nodes'
import { ApiError } from '../lib/apiError'
import { useNodeResources } from '../queries/nodeResources'
import type { DialogControl } from './dialogControl'
import { CloudStillBillsNote } from './nodes/CloudBilling'

const DrainNodeDialog = lazy(() =>
  import('./DrainNodeDialog').then((m) => ({ default: m.DrainNodeDialog })),
)

function DrainFirst({ id, onClose }: { id: string; onClose: () => void }) {
  const { data: node } = useNode(id)
  return (
    <DrainNodeDialog
      node={node}
      control={{
        open: true,
        hideTrigger: true,
        onOpenChange: (next) => {
          if (!next) onClose()
        },
      }}
    />
  )
}

// Only this 409 may be forced; it carries no code of its own.
function isCleanupPending(err: unknown): boolean {
  return (
    err instanceof ApiError &&
    err.status === 409 &&
    err.message.includes('spread cleanup pending')
  )
}

// DELETE /api/v1/nodes/{id} removes the registry row only: it neither
// drains the node nor disconnects a running agent, so the copy says so.
export function DeleteNodeDialog({
  id,
  name,
  control,
  onDeleted,
}: {
  id: string
  name: string
  control?: DialogControl
  onDeleted?: () => void
}) {
  const { t } = useTranslation('nodes')
  const [internalOpen, setInternalOpen] = useState(false)
  const open = control?.open ?? internalOpen
  const setOpen = (next: boolean) => {
    setInternalOpen(next)
    control?.onOpenChange?.(next)
  }
  const deleteNode = useDeleteNode()
  const resources = useNodeResources(id, open)
  const placed = resources.data?.resources ?? []
  // Stays inside this dialog: callers may unmount it once it reports closed.
  const [draining, setDraining] = useState(false)
  const blocked = placed.length > 0
  const canForce = deleteNode.isError && isCleanupPending(deleteNode.error)

  return (
    <>
      {control?.hideTrigger ? null : (
        <Button
          type="button"
          variant="destructive"
          size="sm"
          onClick={() => {
            setOpen(true)
          }}
        >
          <TrashGlassIcon className="size-5" aria-hidden="true" />
          {t('delete.trigger')}
        </Button>
      )}
      {draining ? (
        <Suspense fallback={null}>
          <DrainFirst
            id={id}
            onClose={() => {
              setDraining(false)
              setOpen(false)
            }}
          />
        </Suspense>
      ) : null}
      {blocked ? (
        <ModalShell
          open={open && !draining}
          onOpenChange={setOpen}
          size="sm"
          focusBody
        >
          <ModalHeader>
            <DialogTitle>{t('delete.blockedTitle', { name })}</DialogTitle>
            <DialogDescription>
              {t('delete.blockedDescription')}
            </DialogDescription>
          </ModalHeader>
          <ul
            aria-label={t('delete.blockedList')}
            className="max-h-56 divide-y overflow-y-auto rounded-md border"
          >
            {placed.map((r) => (
              <li key={`${r.kind}/${r.name}`} className="px-3 py-1.5">
                <span className="text-xs text-muted-foreground">
                  {t(`resourcesTab.kind.${r.kind}`)}
                </span>{' '}
                <span className="break-all">{r.name}</span>
              </li>
            ))}
          </ul>
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setOpen(false)
              }}
            >
              {t('drain.cancel')}
            </Button>
            <Button
              type="button"
              onClick={() => {
                setDraining(true)
              }}
            >
              {t('delete.drainFirst')}
            </Button>
          </ModalFooter>
        </ModalShell>
      ) : (
        <ConfirmDialog
          open={open && !draining}
          onOpenChange={(next) => {
            setOpen(next)
            if (!next) {
              deleteNode.reset()
            }
          }}
          tone="destructive"
          title={t('delete.title', { name })}
          description={t('delete.description')}
          requireTyped={name}
          confirmLabel={t(canForce ? 'delete.forceConfirm' : 'delete.confirm')}
          pendingLabel={t('delete.deleting')}
          pending={deleteNode.isPending}
          // Never confirm before it is known which apps run here.
          confirmDisabled={resources.isLoading}
          error={deleteNode.isError ? deleteNode.error.message : null}
          onConfirm={() => {
            deleteNode.mutate(canForce ? { id, force: true } : id, {
              onSuccess: () => {
                setOpen(false)
                onDeleted?.()
                toast.add({
                  title: t('delete.deleted', { name }),
                  type: 'success',
                })
              },
            })
          }}
        >
          <CloudStillBillsNote nodeId={id} />
          {canForce ? (
            <p className="text-sm text-muted-foreground">
              {t('delete.forceWarning')}
            </p>
          ) : null}
          {resources.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {t('resourcesTab.title')}: {resources.error.message}
            </p>
          ) : null}
        </ConfirmDialog>
      )}
    </>
  )
}
