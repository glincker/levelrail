import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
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
import { Alert, AlertDescription } from './ui/alert'
import { Button } from './ui/button'
import { toast } from './ui/toast'
import { useSetPasswordChangeRequired } from '../queries/users'
import type { UserResource } from '../queries/users'

/** RequirePasswordChangeDialog sets or clears a forced password change for one user. */
export function RequirePasswordChangeDialog({
  user,
  controlled,
}: {
  user: UserResource
  /** When set, the dialog has no trigger and a row menu drives it. */
  controlled?: { open: boolean; onOpenChange: (open: boolean) => void }
}) {
  const { t } = useTranslation('settings')
  const [innerOpen, setInnerOpen] = useState(false)
  const open = controlled?.open ?? innerOpen
  const setOpen = controlled?.onOpenChange ?? setInnerOpen
  const mutation = useSetPasswordChangeRequired()
  const requiring = !user.must_change_password

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      mutation.reset()
    }
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        controlled ? null : (
          <DialogTrigger render={<Button variant="outline" size="sm" />}>
            {requiring
              ? t('usersPage.passwordChange.require')
              : t('usersPage.passwordChange.clear')}
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-2">
            <KeyGlassIcon className="size-5" />
            {requiring
              ? t('usersPage.passwordChange.requireTitle', {
                  email: user.email,
                })
              : t('usersPage.passwordChange.clearTitle', { email: user.email })}
          </DialogTitle>
          <DialogDescription>
            {requiring
              ? t('usersPage.passwordChange.requireBody')
              : t('usersPage.passwordChange.clearBody')}
          </DialogDescription>
        </ModalHeader>
        {mutation.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{mutation.error.message}</AlertDescription>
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
            {t('usersPage.passwordChange.cancel')}
          </Button>
          <Button
            type="button"
            variant={requiring ? 'destructive' : 'default'}
            disabled={mutation.isPending}
            onClick={() => {
              mutation.mutate(
                { id: user.id, required: requiring },
                {
                  onSuccess: () => {
                    setOpen(false)
                    toast.add({
                      title: requiring
                        ? t('usersPage.passwordChange.required', {
                            email: user.email,
                          })
                        : t('usersPage.passwordChange.cleared', {
                            email: user.email,
                          }),
                      type: 'success',
                    })
                  },
                },
              )
            }}
          >
            {mutation.isPending
              ? t('usersPage.passwordChange.saving')
              : requiring
                ? t('usersPage.passwordChange.confirmRequire')
                : t('usersPage.passwordChange.confirmClear')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
