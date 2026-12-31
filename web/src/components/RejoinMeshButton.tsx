import { useTranslation } from 'react-i18next'
import { PlugGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useRejoinNodeMesh } from '../queries/mesh'

// POST /api/v1/nodes/{id}/mesh/rejoin, unconfirmed unlike
// RotateMeshKeyDialog: forcing an extra reconcile pass is idempotent and
// non-destructive (internal/api/mesh.go's own doc comment on what
// "rejoin" actually does under the hood), the same "reversible, no data
// lost" reasoning DomainMaintenanceControl already uses to skip a confirm
// dialog for its own toggle.
export function RejoinMeshButton({
  nodeId,
  nodeName,
}: {
  nodeId: string
  nodeName: string
}) {
  const { t } = useTranslation('uiShared')
  const rejoin = useRejoinNodeMesh()

  return (
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={rejoin.isPending}
      onClick={() => {
        rejoin.mutate(nodeId, {
          onSuccess: (result) => {
            toast.add({
              title: t('mesh.requested', { name: nodeName }),
              description: result.requested
                ? t('mesh.fleet')
                : t('mesh.noNudger'),
              type: 'success',
            })
          },
          onError: (error) => {
            toast.add({
              title: t('mesh.failed', { name: nodeName }),
              description: error.message,
              type: 'error',
            })
          },
        })
      }}
    >
      <PlugGlassIcon className="size-5" aria-hidden="true" />
      {rejoin.isPending ? t('mesh.requesting') : t('mesh.rejoin')}
    </Button>
  )
}
