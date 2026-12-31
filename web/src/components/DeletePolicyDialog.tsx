import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useDeletePolicy } from '../queries/iamPolicies'
import type { PolicyResource } from '../queries/iamPolicies'

// DELETE /api/v1/iam/policies/{id} is idempotent and irreversible (no
// undo endpoint), same reasoning RevokeTokenDialog gives for tokens, so
// this is a confirm dialog rather than a bare one-click button.
export function DeletePolicyDialog({ policy }: { policy: PolicyResource }) {
  const { t } = useTranslation('iam')
  const [open, setOpen] = useState(false)
  const deletePolicy = useDeletePolicy()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      deletePolicy.reset()
    }
  }

  return (
    <>
      <Button
        variant="destructive"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        {t('list.delete')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={
          <span className="flex items-center gap-2">
            <TriangleAlertGlassIcon className="size-6 text-destructive" />
            {t('delete.title', { name: policy.name })}
          </span>
        }
        subtitle={t('delete.description')}
        focusBody
      >
        <div className="grid gap-4">
          {deletePolicy.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>{deletePolicy.error.message}</AlertDescription>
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
              {t('builder.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={deletePolicy.isPending}
              onClick={() => {
                deletePolicy.mutate(policy.id, {
                  onSuccess: () => {
                    setOpen(false)
                    toast.add({
                      title: t('delete.deleted', { name: policy.name }),
                      type: 'success',
                    })
                  },
                })
              }}
            >
              {deletePolicy.isPending
                ? t('delete.deleting')
                : t('delete.confirm')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
