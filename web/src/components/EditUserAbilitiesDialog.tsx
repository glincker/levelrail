import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PencilGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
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
import { AbilitiesField } from './AbilitiesField'
import { RoleSelect } from './RoleSelect'
import { toast } from './ui/toast'
import { useUpdateUserAbilities } from '../queries/users'
import type { UserResource } from '../queries/users'
import { useRoles, roleForAbilities } from '../queries/roles'
import type { Ability } from '../types/token'

// PUT /api/v1/users/{id}/abilities: AbilityRoot-gated, and refuses
// id === the caller's own user (handleUpdateUserAbilities's own doc
// comment, the self-lockout guard: a root user can never edit their own
// abilities, only another root user can). UserTable is responsible for
// never rendering this dialog's trigger on the caller's own row in the
// first place, so the restriction is visible in the UI, not just
// enforced server-side after a wasted round trip.
export function EditUserAbilitiesDialog({
  user,
  controlled,
}: {
  user: UserResource
  /** When set, the dialog has no trigger and a row menu drives it. */
  controlled?: { open: boolean; onOpenChange: (open: boolean) => void }
}) {
  const [innerOpen, setInnerOpen] = useState(false)
  const open = controlled?.open ?? innerOpen
  const setOpen = controlled?.onOpenChange ?? setInnerOpen
  // Null means untouched, so a dialog opened by its row menu starts from the user.
  const [choice, setAbilities] = useState<Ability[] | null>(null)
  const abilities = choice ?? user.abilities
  const updateAbilities = useUpdateUserAbilities()
  const { data: roles } = useRoles()
  const { t } = useTranslation('teams')

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setAbilities(null)
      updateAbilities.reset()
    }
  }

  function handleSave() {
    const matchedRole = roleForAbilities(roles, abilities)
    updateAbilities.mutate(
      {
        id: user.id,
        ...(matchedRole ? { role: matchedRole.name } : { abilities }),
      },
      {
        onSuccess: () => {
          handleOpenChange(false)
          toast.add({
            title: t('editAbilities.saved', { email: user.email }),
            type: 'success',
          })
        },
      },
    )
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        controlled ? null : (
          <DialogTrigger render={<Button variant="outline" size="sm" />}>
            <PencilGlassIcon size="1.4em" />
            {t('editAbilities.open')}
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('editAbilities.title', { email: user.email })}
          </DialogTitle>
          <DialogDescription>
            {t('editAbilities.description')}
          </DialogDescription>
        </ModalHeader>

        <div className="space-y-4">
          <RoleSelect
            roles={roles}
            abilities={abilities}
            onChange={setAbilities}
          />
          <AbilitiesField value={abilities} onChange={setAbilities} />
        </div>

        {abilities.length === 0 ? (
          <p role="status" className="text-sm text-muted-foreground">
            {t('abilitiesDialog.chooseOne')}
          </p>
        ) : null}

        {updateAbilities.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{updateAbilities.error.message}</AlertDescription>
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
            {t('editAbilities.cancel')}
          </Button>
          <Button
            type="button"
            disabled={updateAbilities.isPending || abilities.length === 0}
            onClick={handleSave}
          >
            {updateAbilities.isPending
              ? t('editAbilities.saving')
              : t('editAbilities.save')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}
