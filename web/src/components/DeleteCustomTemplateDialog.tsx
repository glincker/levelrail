import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { DialogControl } from './dialogControl'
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
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useDeleteCustomTemplate } from '../queries/customTemplates'

// One custom template's delete action (DELETE
// /api/v1/templates/custom/{id}), the "Your templates" counterpart to
// DeleteAppDialog: destructive and irreversible (there is no undo), so
// a confirm dialog, not a bare one-click button in the marketplace
// grid. Deleting a template never touches the app it was saved from.
export function DeleteCustomTemplateDialog({
  id,
  name,
  control,
}: {
  id: string
  name: string
  control?: DialogControl
}) {
  const { t } = useTranslation('templates')
  const [internalOpen, setInternalOpen] = useState(false)
  const open = control?.open ?? internalOpen
  const setOpen = (next: boolean) => {
    setInternalOpen(next)
    control?.onOpenChange?.(next)
  }
  const deleteTemplate = useDeleteCustomTemplate()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      deleteTemplate.reset()
    }
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        control?.hideTrigger ? null : (
          <DialogTrigger
            render={
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={t('customDelete.ariaLabel', { name })}
              />
            }
          >
            <TrashGlassIcon className="size-5" aria-hidden="true" />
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
            {t('customDelete.title', { name })}
          </DialogTitle>
          <DialogDescription>{t('customDelete.body')}</DialogDescription>
        </ModalHeader>
        {deleteTemplate.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{deleteTemplate.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              handleOpenChange(false)
            }}
          >
            {t('customDelete.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={deleteTemplate.isPending}
            onClick={() => {
              deleteTemplate.mutate(id, {
                onSuccess: () => {
                  setOpen(false)
                  toast.add({
                    title: t('customDelete.toast', { name }),
                    type: 'success',
                  })
                },
              })
            }}
          >
            {deleteTemplate.isPending
              ? t('customDelete.pending')
              : t('customDelete.confirm')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
