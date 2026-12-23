import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { useRevokeAgentTokens } from '../queries/aiControl'

export function RevokeAgentTokensDialog({ disabled }: { disabled: boolean }) {
  const { t } = useTranslation('settings')
  const [open, setOpen] = useState(false)
  const revoke = useRevokeAgentTokens()

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) revoke.reset()
  }

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        disabled={disabled}
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        {t('aiControl.revoke.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={
          <span className="flex items-center gap-2">
            <TriangleAlertGlassIcon className="size-6 text-destructive" />
            {t('aiControl.revoke.title')}
          </span>
        }
        subtitle={t('aiControl.revoke.description')}
        focusBody
      >
        <div className="grid gap-4">
          {revoke.isError ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>{revoke.error.message}</AlertDescription>
            </Alert>
          ) : null}
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => handleOpenChange(false)}
            >
              {t('aiControl.revoke.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={revoke.isPending}
              onClick={() =>
                revoke.mutate(undefined, {
                  onSuccess: (r) => {
                    setOpen(false)
                    toast.add({
                      title: t('aiControl.revoke.done', { count: r.revoked }),
                      type: 'success',
                    })
                  },
                })
              }
            >
              {revoke.isPending
                ? t('aiControl.revoke.revoking')
                : t('aiControl.revoke.confirm')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}
