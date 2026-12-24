import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  IdCardLanyardGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { EnvironmentGrantsEditor } from './EnvironmentGrantsEditor'
import { StepUpDialog } from '../env/StepUpDialog'
import { useStepUpGate } from '../../hooks/useStepUpGate'
import { formatDate } from '../../lib/format'
import { isStepUpRequired } from '../../queries/envProtection'
import { useRoles } from '../../queries/roles'
import {
  grantsQueryOptions,
  useAssignRole,
  useEnvironmentChoices,
} from '../../queries/userAccess'
import type { UserResource } from '../../queries/users'

const STEP_UP_SCOPE = { action: 'manage', app: 'roles' } as const

// Offered, and preselected, only while a temporary grant is running.
const KEEP = { value: 'keep', label: 'userRole.keep' } as const

const DURATIONS = [
  { value: 'permanent', label: 'userRole.permanent' },
  { value: '1h', label: 'userRole.hour1' },
  { value: '8h', label: 'userRole.hours8' },
  { value: '24h', label: 'userRole.hours24' },
  { value: '168h', label: 'userRole.days7' },
] as const

export function UserRoleDialog({
  user,
  controlled,
}: {
  user: UserResource
  /** When set, the dialog has no trigger and a row menu drives it. */
  controlled?: { open: boolean; onOpenChange: (open: boolean) => void }
}) {
  const { t } = useTranslation('access')
  const [innerOpen, setInnerOpen] = useState(false)
  const open = controlled?.open ?? innerOpen
  const setOpen = controlled?.onOpenChange ?? setInnerOpen
  // Null means untouched, so a dialog opened by its parent starts from the user.
  const [roleChoice, setRoleChoice] = useState<string | null>(null)
  const [grantsChoice, setGrantsChoice] = useState<string[] | null>(null)
  const [durationChoice, setDurationChoice] = useState<string | null>(null)
  const { data: roles } = useRoles()
  const assign = useAssignRole()
  // Other failures show in the dialog through assign.error.
  const gate = useStepUpGate(() => undefined)

  const roleId = roleChoice ?? user.role_id ?? ''
  const active = Boolean(user.role_expires_at)
  const duration = durationChoice ?? (active ? KEEP.value : 'permanent')
  const durations = active ? [KEEP, ...DURATIONS] : DURATIONS
  const roleChanged = roleId !== (user.role_id ?? '')
  const keepRole = duration === KEEP.value && !roleChanged
  const needsDuration = duration === KEEP.value && roleChanged

  const selected = roles.find((r) => r.id === roleId)
  const granted = selected?.visibility === 'granted'
  const environments = useEnvironmentChoices(open && granted)
  const savedGrants = useQuery({
    ...grantsQueryOptions(user.id),
    enabled: open && granted,
  })
  // Grants are a full replace, so nothing is written before they are known.
  const grants = grantsChoice ?? savedGrants.data
  const nothingToSave = granted ? grants === undefined : keepRole
  const saveError = isStepUpRequired(assign.error) ? null : assign.error
  const failure = saveError ?? (granted ? savedGrants.error : null)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setRoleChoice(null)
      setGrantsChoice(null)
      setDurationChoice(null)
      assign.reset()
    }
  }

  async function save() {
    const timed = !keepRole && duration !== 'permanent'
    await assign.mutateAsync({
      userId: user.id,
      ...(keepRole ? {} : { roleId }),
      ...(granted ? { environmentIds: grants } : {}),
      ...(timed ? { expiresIn: duration } : {}),
    })
    handleOpenChange(false)
    const key = keepRole
      ? 'userRole.toastGrants'
      : timed
        ? 'userRole.toastTimed'
        : 'userRole.toast'
    toast.add({
      title: t(key, { email: user.email, role: selected?.name ?? '' }),
      type: 'success',
    })
  }

  function durationHelp() {
    if (needsDuration) return t('userRole.chooseDuration')
    if (!user.role_expires_at) return t('userRole.durationHint')
    return t('userRole.until', {
      time: formatDate(user.role_expires_at, ''),
    })
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={handleOpenChange}
      size="sm"
      trigger={
        controlled ? null : (
          <DialogTrigger render={<Button variant="outline" size="sm" />}>
            <IdCardLanyardGlassIcon size="1.4em" />
            {t('userRole.trigger')}
          </DialogTrigger>
        )
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('userRole.title', { email: user.email })}
          </DialogTitle>
          <DialogDescription>{t('userRole.description')}</DialogDescription>
        </ModalHeader>
        <div className="space-y-4">
          <Field>
            <FieldLabel htmlFor="user-role-select">
              {t('userRole.label')}
            </FieldLabel>
            <Select
              value={roleId}
              onValueChange={(next) => {
                setRoleChoice(next ?? '')
              }}
            >
              <SelectTrigger id="user-role-select" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {roles
                  .filter((r) => r.id !== undefined)
                  .map((r) => (
                    <SelectItem key={r.id} value={r.id ?? ''}>
                      {r.name}
                    </SelectItem>
                  ))}
              </SelectContent>
            </Select>
            <FieldDescription className="text-xs">
              {selected?.description}
            </FieldDescription>
          </Field>
          <Field>
            <FieldLabel htmlFor="user-role-duration">
              {t('userRole.durationLabel')}
            </FieldLabel>
            <Select
              value={duration}
              items={durations.map((d) => ({
                value: d.value,
                label: t(d.label),
              }))}
              onValueChange={(next) => {
                setDurationChoice(next)
              }}
            >
              <SelectTrigger id="user-role-duration" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {durations.map((d) => (
                  <SelectItem key={d.value} value={d.value}>
                    {t(d.label)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <FieldDescription className="text-xs">
              {durationHelp()}
            </FieldDescription>
          </Field>
          {granted ? (
            <EnvironmentGrantsEditor
              environments={environments.data ?? []}
              loading={environments.isLoading || savedGrants.isLoading}
              value={grants ?? []}
              onChange={setGrantsChoice}
            />
          ) : null}
        </div>
        {failure ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{failure.message}</AlertDescription>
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
            {t('userRole.cancel')}
          </Button>
          <Button
            type="button"
            disabled={
              assign.isPending ||
              roleId === '' ||
              needsDuration ||
              nothingToSave
            }
            onClick={() => {
              void gate.guard(STEP_UP_SCOPE, save)
            }}
          >
            {assign.isPending ? t('userRole.saving') : t('userRole.save')}
          </Button>
        </ModalFooter>
        <StepUpDialog
          scope={gate.pending?.scope ?? null}
          description={t('userRole.stepUp')}
          onVerified={() => {
            void gate.onVerified()
          }}
          onCancel={gate.cancel}
        />
      </div>
    </ModalShell>
  )
}
