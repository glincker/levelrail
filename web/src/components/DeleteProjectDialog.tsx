import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CascadeContents, CascadeDeleteOption } from './CascadeDeleteOption'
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
import { useCascadeMembers } from '../queries/cascadeMembers'
import { useDeleteProject } from '../queries/projects'
import { PROJECT_CLEANUP_KINDS, type CleanupKind } from '../queries/removalPlan'
import { CleanupKindOptions } from './apps/RemovalPlan'
import { toastLeftovers } from './apps/removalToast'
import { ProjectDeleteImpact } from './projects/ProjectDeleteImpact'

// Without cascade the delete only removes the label; with it, members go too.
export function DeleteProjectDialog({
  id,
  name,
  onDeleted,
  open: controlledOpen,
  onOpenChange,
}: {
  id: string
  name: string
  /** Called after a successful delete, so a caller on the project's own
   *  detail page (which no longer has anything to show once its project
   *  is gone) can navigate away; the list page doesn't need this, its
   *  row just disappears via useDeleteProject's own list invalidation. */
  onDeleted?: () => void
  /** Controlled mode: a menu item opens the dialog and no trigger button renders. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
}) {
  const [innerOpen, setInnerOpen] = useState(false)
  const controlled = controlledOpen !== undefined
  const open = controlled ? controlledOpen : innerOpen
  const setOpen = (next: boolean) => {
    setInnerOpen(next)
    onOpenChange?.(next)
  }
  const [cascade, setCascade] = useState(false)
  const [cleanup, setCleanup] = useState<CleanupKind[]>([])
  const [typed, setTyped] = useState('')
  const deleteProject = useDeleteProject()
  const contents = useCascadeMembers({ kind: 'project', id }, open && cascade)
  const blocked = cascade && (typed !== name || !contents.ready)
  const { t } = useTranslation('common')
  const { t: tImpact } = useTranslation('projectMove')

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      deleteProject.reset()
      setCascade(false)
      setCleanup([])
      setTyped('')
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
            {t('deleteProject.trigger')}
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
            {t('deleteProject.title', { name })}
          </DialogTitle>
          <DialogDescription>
            {cascade
              ? t('deleteProject.cascadeDescription')
              : tImpact('deleteImpact.description')}
          </DialogDescription>
        </ModalHeader>
        {deleteProject.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {deleteProject.error.message}
          </p>
        ) : null}
        <CascadeDeleteOption checked={cascade} onChange={setCascade} />
        {open && !cascade ? <ProjectDeleteImpact id={id} /> : null}
        {cascade ? (
          <>
            <CleanupKindOptions
              kinds={PROJECT_CLEANUP_KINDS}
              value={cleanup}
              onChange={setCleanup}
            />
            <CascadeContents
              name={name}
              contents={contents}
              typed={typed}
              onTyped={setTyped}
            />
          </>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              handleOpenChange(false)
            }}
          >
            {t('deleteProject.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={deleteProject.isPending || blocked}
            onClick={() => {
              deleteProject.mutate(
                { id, cascade, cleanup },
                {
                  onSuccess: (left) => {
                    setOpen(false)
                    toast.add({
                      title: t('deleteProject.deleted', { name }),
                      type: 'success',
                    })
                    toastLeftovers(name, left)
                    onDeleted?.()
                  },
                },
              )
            }}
          >
            {t(
              deleteProject.isPending
                ? 'deleteProject.pending'
                : 'deleteProject.confirm',
            )}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
