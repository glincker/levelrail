import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CascadeContents, CascadeDeleteOption } from './CascadeDeleteOption'
import { TrashGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useDeleteEnvironment } from '../queries/environments'
import { useCascadeMembers } from '../queries/cascadeMembers'
import { EnvironmentVarsLost } from './EnvironmentVarsLost'

// Without cascade, members survive untagged; with it, they go too.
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
  const [typed, setTyped] = useState('')
  const deleteEnvironment = useDeleteEnvironment(projectId)
  const contents = useCascadeMembers({ kind: 'environment', id }, open)
  const blocked = cascade && (typed !== name || !contents.ready)
  const { t } = useTranslation('common')
  const { t: tEnv } = useTranslation('environments')
  const tagged = contents.members.map((m) => m.name).join(', ')

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      deleteEnvironment.reset()
      setCascade(false)
      setTyped('')
    }
  }

  return (
    <>
      <Button
        variant="ghost"
        size="sm"
        aria-label={t('deleteEnvironment.triggerLabel', { name })}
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
            {t('deleteEnvironment.title', { name })}
          </span>
        }
        subtitle={t(
          cascade
            ? 'deleteEnvironment.cascadeDescription'
            : 'deleteEnvironment.description',
        )}
        focusBody
      >
        <div className="grid gap-4">
          {deleteEnvironment.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {deleteEnvironment.error.message}
            </p>
          ) : null}
          {!cascade && contents.members.length > 0 ? (
            <p className="text-sm break-words text-foreground" role="status">
              {tEnv('deleteAffects', {
                count: contents.members.length,
                apps: tagged,
              })}
            </p>
          ) : null}
          {open ? <EnvironmentVarsLost id={id} /> : null}
          <CascadeDeleteOption checked={cascade} onChange={setCascade} />
          {cascade ? (
            <CascadeContents
              name={name}
              contents={contents}
              typed={typed}
              onTyped={setTyped}
            />
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                handleOpenChange(false)
              }}
            >
              {t('deleteEnvironment.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={deleteEnvironment.isPending || blocked}
              onClick={() => {
                deleteEnvironment.mutate(
                  { id, cascade },
                  {
                    onSuccess: () => {
                      setOpen(false)
                      toast.add({
                        title: t('deleteEnvironment.deleted', { name }),
                        type: 'success',
                      })
                      onDeleted?.()
                    },
                  },
                )
              }}
            >
              {t(
                deleteEnvironment.isPending
                  ? 'deleteEnvironment.pending'
                  : 'deleteEnvironment.confirm',
              )}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
