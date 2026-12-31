import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RefreshCwGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useRotatePipelineOIDCKey } from '../queries/pipelineOidc'
import { formatDateTime } from '@/lib/formatDate'

// Confirm-dialog for POST /api/v1/pipelines/oidc/rotate-key, mirroring
// RotateMeshKeyDialog's shape: the previous signing key is not removed
// on rotation, it stays published in the JWKS until its grace period
// elapses, so a token minted moments before rotation keeps verifying.
// The warning below exists because that propagation window is easy to
// get wrong: an operator who assumes "rotated" means "the old key is
// gone" could otherwise revoke it elsewhere too early.
export function RotatePipelineOIDCKeyDialog() {
  const { t } = useTranslation('pipelines')
  const [open, setOpen] = useState(false)
  const rotate = useRotatePipelineOIDCKey()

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
        {t('oidcRotate.button')}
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
            {t('oidcRotate.title')}
          </span>
        }
        subtitle={t('oidcRotate.subtitle')}
        focusBody
      >
        <div className="grid gap-4">
          {rotate.isError ? (
            <p role="alert" className="text-sm text-destructive">
              {rotate.error.message}
            </p>
          ) : null}
          {rotate.isSuccess ? (
            <p className="text-sm text-muted-foreground">
              {t('oidcRotate.result', {
                newKey: rotate.data.new_kid,
                oldKey: rotate.data.old_kid,
                time: formatDateTime(new Date(rotate.data.retire_at)),
              })}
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
              {t('oidcRotate.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={rotate.isPending}
              onClick={() => {
                rotate.mutate(undefined, {
                  onSuccess: (result) => {
                    toast.add({
                      title: t('oidcRotate.toastTitle'),
                      description: t('oidcRotate.toastDescription', {
                        time: formatDateTime(new Date(result.retire_at)),
                      }),
                      type: 'success',
                    })
                  },
                })
              }}
            >
              {rotate.isPending
                ? t('oidcRotate.rotating')
                : t('oidcRotate.rotate')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
