import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import {
  useDeleteAppLogin,
  useDeleteDatabaseUser,
} from '../../queries/databaseAccess'

/** DeleteUserDialog confirms before dropping a login; name is null while closed. */
export function DeleteUserDialog({
  databaseName,
  name,
  appDatabase = false,
  onClose,
}: {
  databaseName: string
  name: string | null
  /** The login owns its own database, which can be dropped with it. */
  appDatabase?: boolean
  onClose: () => void
}) {
  const { t } = useTranslation('databaseAccess')
  const del = useDeleteDatabaseUser(databaseName)
  const delApp = useDeleteAppLogin(databaseName)
  const [withData, setWithData] = useState(false)
  const [typed, setTyped] = useState('')
  const dataId = useId()
  const typedId = useId()
  const dropData = appDatabase && withData
  const pending = del.isPending || delApp.isPending

  function close() {
    setWithData(false)
    setTyped('')
    onClose()
  }

  function confirm() {
    if (!name || (dropData && typed !== name)) return
    ;(dropData ? delApp : del).mutate(name, {
      onSuccess: () => {
        toast.add({
          title: t(dropData ? 'users.deleteDataToast' : 'users.deleteToast', {
            name,
          }),
          type: 'success',
        })
        close()
      },
      onError: (err) =>
        toast.add({
          title: t('users.failedToast'),
          description: err.message,
          type: 'error',
        }),
    })
  }

  return (
    <ModalShell
      open={name !== null}
      onOpenChange={(open) => {
        if (!open) close()
      }}
      size="md"
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('users.deleteTitle', { name: name ?? '' })}
          </DialogTitle>
          <DialogDescription>
            {t(dropData ? 'users.deleteDataBody' : 'users.deleteBody')}
          </DialogDescription>
        </ModalHeader>
        {appDatabase ? (
          <div className="flex items-center gap-2">
            <Checkbox
              id={dataId}
              checked={withData}
              onCheckedChange={(checked) => {
                setWithData(checked === true)
                setTyped('')
              }}
            />
            <Label htmlFor={dataId}>{t('users.deleteData')}</Label>
          </div>
        ) : null}
        {dropData ? (
          <div className="space-y-1.5">
            <Label htmlFor={typedId}>
              {t('users.deleteDataType', { name: name ?? '' })}
            </Label>
            <Input
              id={typedId}
              value={typed}
              autoComplete="off"
              spellCheck={false}
              className="font-mono"
              onChange={(event) => {
                setTyped(event.target.value)
              }}
            />
          </div>
        ) : null}
        <ModalFooter>
          <Button variant="outline" onClick={close}>
            {t('users.cancel')}
          </Button>
          <Button
            variant="destructive"
            disabled={pending || (dropData && typed !== name)}
            onClick={confirm}
          >
            {t(dropData ? 'users.deleteDataConfirm' : 'users.deleteConfirm')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
