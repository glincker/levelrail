import { useState } from 'react'
import { CascadeDeleteOption } from './CascadeDeleteOption'
import { TrashGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useDeleteEnvironment } from '../queries/environments'

// Mirrors DeleteProjectDialog: the only thing worth confirming is that
// any app tagged with this environment survives, simply untagged again
// (store.DB.DeleteEnvironment's own ON DELETE SET NULL foreign key).
export function DeleteEnvironmentDialog({
  id,
  name,
  projectId,
  onDeleted,
}: {
  id: string
  name: string
  projectId: string
  onDeleted?: () => void
}) {
  const [open, setOpen] = useState(false)
  const [cascade, setCascade] = useState(false)
  const deleteEnvironment = useDeleteEnvironment(projectId)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      deleteEnvironment.reset()
    }
  }

  return (
    <>
      <Button
        variant="ghost"
        size="sm"
        aria-label={`Delete ${name}`}
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <TrashGlassIcon className="size-5" aria-hidden="true" />
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={
          <span className="flex items-center gap-1.5 text-destructive">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            Delete &ldquo;{name}&rdquo;?
          </span>
        }
        subtitle="Any app tagged with this environment keeps running exactly as it is, it just becomes untagged again. This cannot be undone from here."
        focusBody
      >
        <div className="grid gap-4">
          {deleteEnvironment.isError ? (
            <p className="text-sm text-destructive">
              {deleteEnvironment.error.message}
            </p>
          ) : null}
          <CascadeDeleteOption checked={cascade} onChange={setCascade} />
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={deleteEnvironment.isPending}
              onClick={() => {
                deleteEnvironment.mutate(
                  { id, cascade },
                  {
                    onSuccess: () => {
                      setOpen(false)
                      toast.add({
                        title: `Environment "${name}" deleted.`,
                        type: 'success',
                      })
                      onDeleted?.()
                    },
                  },
                )
              }}
            >
              {deleteEnvironment.isPending ? 'Deleting...' : 'Delete'}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
