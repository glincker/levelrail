import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CascadeDeleteOption } from './CascadeDeleteOption'
import { TrashGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useDeleteOrganization } from '../queries/organizations'

// Mirrors DeleteProjectDialog exactly: the only thing worth confirming
// is that member projects survive, unmodified, simply organization-less
// again, never deleted (store.DB.DeleteOrganization's own ON DELETE SET
// NULL foreign key).
export function DeleteOrganizationDialog({
  id,
  name,
  onDeleted,
  projectCount,
  open: controlledOpen,
  onOpenChange,
}: {
  id: string
  name: string
  onDeleted?: () => void
  // Known only when the caller has the project list; omitted otherwise.
  projectCount?: number
  // Controlled mode (opened from a card menu) renders no trigger button.
  open?: boolean
  onOpenChange?: (open: boolean) => void
}) {
  const { t } = useTranslation('settings')
  const [innerOpen, setInnerOpen] = useState(false)
  const controlled = controlledOpen !== undefined
  const open = controlled ? controlledOpen : innerOpen
  const setOpen = controlled
    ? (onOpenChange ?? (() => undefined))
    : setInnerOpen
  const [cascade, setCascade] = useState(false)
  const deleteOrganization = useDeleteOrganization()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      deleteOrganization.reset()
    }
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        controlled ? null : (
          <DialogTrigger render={<Button variant="destructive" size="sm" />}>
            <TrashGlassIcon className="size-5" aria-hidden="true" />
            Delete
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-1.5 text-destructive">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            Delete &ldquo;{name}&rdquo;?
          </DialogTitle>
          <DialogDescription>
            This removes the organization label only. Any projects filed under
            it keep running exactly as they are, they just become
            organization-less again. This cannot be undone from here.
          </DialogDescription>
        </ModalHeader>
        {projectCount !== undefined && projectCount > 0 ? (
          <p className="text-sm text-foreground">
            {t('organizationsList.deleteHolds', { count: projectCount })}
          </p>
        ) : null}
        {deleteOrganization.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {deleteOrganization.error.message}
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
            disabled={deleteOrganization.isPending}
            onClick={() => {
              deleteOrganization.mutate(
                { id, cascade },
                {
                  onSuccess: () => {
                    setOpen(false)
                    toast.add({
                      title: `Organization "${name}" deleted.`,
                      type: 'success',
                    })
                    onDeleted?.()
                  },
                },
              )
            }}
          >
            {deleteOrganization.isPending
              ? 'Deleting...'
              : 'Delete organization'}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
