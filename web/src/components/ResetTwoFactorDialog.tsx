import { useCallback, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { StepUpDialog } from './env/StepUpDialog'
import { useStepUpGate } from '../hooks/useStepUpGate'
import { resetUserTwoFactor } from '../queries/userTwoFactor'
import type { UserResource } from '../queries/users'

export function ResetTwoFactorDialog({
  user,
  controlled,
}: {
  user: UserResource
  controlled: { open: boolean; onOpenChange: (open: boolean) => void }
}) {
  const { t } = useTranslation('settings')
  const [failure, setFailure] = useState('')
  const reset = useMutation({ mutationFn: resetUserTwoFactor })
  const onError = useCallback((error: unknown) => {
    setFailure(error instanceof Error ? error.message : String(error))
  }, [])
  const gate = useStepUpGate(onError)

  async function run() {
    await reset.mutateAsync(user.id)
    toast.add({
      title: t('usersPage.twoFactorReset.done', { email: user.email }),
    })
    controlled.onOpenChange(false)
  }

  return (
    <>
      <Dialog
        open={controlled.open}
        onOpenChange={(open) => {
          setFailure('')
          controlled.onOpenChange(open)
        }}
      >
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle>{t('usersPage.twoFactorReset.title')}</DialogTitle>
            <DialogDescription>
              {t('usersPage.twoFactorReset.body', { email: user.email })}
            </DialogDescription>
          </DialogHeader>
          {failure ? (
            <Alert variant="destructive">
              <TriangleAlertGlassIcon
                className="text-tone-warning"
                size="1.7em"
              />
              <AlertDescription>{failure}</AlertDescription>
            </Alert>
          ) : null}
          <DialogFooter>
            <Button
              type="button"
              variant="destructive"
              disabled={reset.isPending}
              onClick={() => {
                setFailure('')
                void gate.guard(
                  { action: 'manage', app: `user-2fa-reset:${user.id}` },
                  run,
                )
              }}
            >
              {t('usersPage.twoFactorReset.confirm')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
      <StepUpDialog
        scope={gate.pending?.scope ?? null}
        description={t('usersPage.twoFactorReset.stepUp')}
        onVerified={() => {
          void gate.onVerified()
        }}
        onCancel={gate.cancel}
      />
    </>
  )
}

// ref: 75a673aa38d7
