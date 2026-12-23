import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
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
import { useDeleteRole } from '../../queries/roles'
import type { RoleResource } from '../../queries/roles'

export function DeleteRoleDialog({ role }: { role: RoleResource }) {
  const { t } = useTranslation('access')
  const [open, setOpen] = useState(false)
  const del = useDeleteRole()
  const inUse = (role.user_count ?? 0) > 0

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) {
          del.reset()
        }
      }}
      size="sm"
      trigger={
        <DialogTrigger render={<Button variant="destructive" size="sm" />}>
          {t('roles.table.delete')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle className="flex items-center gap-2">
            <TriangleAlertGlassIcon className="size-6 text-destructive" />
            {t('roles.deleteDialog.title', { name: role.name })}
          </DialogTitle>
          <DialogDescription>
            {t('roles.deleteDialog.description')}
          </DialogDescription>
        </ModalHeader>
        {inUse ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>
              {t('roles.deleteDialog.inUse', { count: role.user_count })}
            </AlertDescription>
          </Alert>
        ) : null}
        {del.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{del.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              setOpen(false)
            }}
          >
            {t('roles.deleteDialog.cancel')}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={del.isPending || inUse || !role.id}
            onClick={() => {
              if (!role.id) {
                return
              }
              del.mutate(role.id, {
                onSuccess: () => {
                  setOpen(false)
                  toast.add({
                    title: t('roles.toast.deleted', { name: role.name }),
                    type: 'success',
                  })
                },
              })
            }}
          >
            {del.isPending
              ? t('roles.deleteDialog.deleting')
              : t('roles.deleteDialog.confirm')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
