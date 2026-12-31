import { useTranslation } from 'react-i18next'
import { useState } from 'react'
import { RefreshCwGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useRotateNodeMeshKey } from '../queries/mesh'

// Confirm-dialog for POST /api/v1/nodes/{id}/mesh/rotate-key, mirroring
// CordonNodeDialog's shape (open state reset on close, inline error,
// disabled-while-pending submit button): rotating a node's live
// WireGuard identity is a moderately risky operator action, the same
// class CordonNodeDialog itself calls out ("deserves a real confirm step
// rather than a bare toggle"), and here the stakes are one notch higher
// still, a brief mesh reconnect blip is a real, named possibility
// (internal/api/mesh.go's own doc comment), not just a placement change.
export function RotateMeshKeyDialog({
  nodeId,
  nodeName,
}: {
  nodeId: string
  nodeName: string
}) {
  const { t } = useTranslation('panelCopy')
  const [open, setOpen] = useState(false)
  const rotate = useRotateNodeMeshKey()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      rotate.reset()
    }
  }

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
        {t('meshKey.rotate')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={
          <span className="flex items-center gap-1.5">
            <TriangleAlertGlassIcon
              className="size-6 text-amber-600"
              aria-hidden="true"
            />
            {t('meshKey.title', { name: nodeName })}
          </span>
        }
        subtitle={t('meshKey.subtitle')}
        focusBody
      >
        <div className="grid gap-4">
          {rotate.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {rotate.error.message}
            </p>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              {t('meshKey.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={rotate.isPending}
              onClick={() => {
                rotate.mutate(nodeId, {
                  onSuccess: () => {
                    setOpen(false)
                    toast.add({
                      title: t('meshKey.done', { name: nodeName }),
                      description: t('meshKey.waiting'),
                      type: 'success',
                    })
                  },
                })
              }}
            >
              {rotate.isPending ? t('meshKey.rotating') : t('meshKey.rotate')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
