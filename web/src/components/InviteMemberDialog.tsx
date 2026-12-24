import { useRef, useState, type ReactNode } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm } from 'react-hook-form'
import { z } from 'zod'
import {
  EyeGlassIcon,
  MailGlassIcon,
  RocketGlassIcon,
  ShieldGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { PresetCards, type PresetCard } from './schedule/PresetCards'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { useCreateInvite } from '../queries/invites'
import { useRoles, type RoleResource } from '../queries/roles'
import { useExperimentalFeatures } from '../hooks/useExperimental'
import { isFeatureVisible } from '../lib/experimental'
import { hasAbility } from '../types/token'
import type { Ability } from '../types/token'
import type { CreateInviteResponse } from '../queries/invites'
import { InviteCreatedModal } from './invite/InviteCreatedModal'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'

// AbilityWrite-gated (POST /api/v1/invites, internal/api/invites.go's
// handleCreateInvite doc comment), not AbilityRoot: any session holding
// 'write' can reach this dialog's action. An invite always applies a
// curated role rather than hand-picked abilities: the extra
// AbilitiesField checkbox grid earns its complexity for an admin
// creating an account directly (CreateUserDialog), not for a one-line
// "invite someone" action, so this intentionally offers less.
const inviteMemberSchema = z.object({
  email: z
    .string()
    .trim()
    .min(1, 'Email is required')
    .email('Enter a valid email'),
  role: z.string().min(1),
})

type InviteMemberFormValues = z.infer<typeof inviteMemberSchema>

// Root implies everything, so it ranks above any role that lists fewer abilities.
function roleRank(role: RoleResource): number {
  return role.abilities.includes('root')
    ? Number.MAX_SAFE_INTEGER
    : role.abilities.length
}

// Built-in roles shown as cards, least privileged first; custom roles live under Advanced.
const ROLE_CARDS: { id: string; icon: ReactNode }[] = [
  { id: 'viewer', icon: <EyeGlassIcon size="1.4em" /> },
  { id: 'operator', icon: <RocketGlassIcon size="1.4em" /> },
  { id: 'admin', icon: <ShieldGlassIcon size="1.4em" /> },
]

// onCreated lets the Users settings page remember this invite's link
// (InvitesTable's own "known only for invites created this page session"
// doc comment explains why: the server never returns a plaintext token
// twice), so the pending list's copy button works immediately for an
// invite created without navigating away first.
//
// callerAbilities is the signed-in session's own resolved abilities: the
// role picker below only ever offers a role whose abilities are a subset
// of callerAbilities, a UX nicety mirroring handleCreateInvite's own
// server-side privilege cap (invites.go), which is the actual security
// boundary either way.
export function InviteMemberDialog({
  callerAbilities,
  onCreated,
  defaultOpen = false,
}: {
  callerAbilities: Ability[]
  defaultOpen?: boolean
  onCreated?: (invite: CreateInviteResponse) => void
}) {
  const [open, setOpen] = useState(defaultOpen)
  const [created, setCreated] = useState<CreateInviteResponse | null>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const { t } = useTranslation('connectSetup')
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const tRole = useUntypedNamespaceT('connectSetup')
  const createInvite = useCreateInvite()
  const { data: roles } = useRoles()
  const accessRoles = isFeatureVisible(
    'access-roles',
    useExperimentalFeatures(),
  )
  const grantableRoles = roles
    .filter(
      (role) =>
        accessRoles ||
        (role.builtin !== false && role.visibility !== 'granted'),
    )
    .filter((role) =>
      role.abilities.every((a) => hasAbility(callerAbilities, a)),
    )
  // Least privilege: the role with the fewest abilities the caller can grant.
  const defaultRole = [...grantableRoles].sort(
    (x, y) => roleRank(x) - roleRank(y),
  )[0]?.name
  const roleCards: PresetCard[] = ROLE_CARDS.filter((c) =>
    grantableRoles.some((r) => r.name === c.id),
  ).map((c) => ({
    id: c.id,
    icon: c.icon,
    label: tRole(`invite.roles.${c.id}.label`),
    caption: tRole(`invite.roles.${c.id}.caption`),
  }))
  const { control, register, handleSubmit, formState, reset, setValue, watch } =
    useForm<InviteMemberFormValues>({
      resolver: zodResolver(inviteMemberSchema),
      defaultValues: { email: '', role: defaultRole ?? 'viewer' },
    })

  const selectedRole = watch('role')

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setCreated(null)
      setAdvancedOpen(false)
      reset()
      createInvite.reset()
    }
  }

  const onSubmit = handleSubmit((values) => {
    createInvite.mutate(
      { email: values.email.trim(), role: values.role },
      {
        onSuccess: (invite) => {
          setCreated(invite)
          onCreated?.(invite)
        },
      },
    )
  })

  return (
    <>
      <Button
        ref={triggerRef}
        type="button"
        onClick={() => {
          setOpen(true)
        }}
      >
        <MailGlassIcon size="1.4em" />
        {t('invite.trigger')}
      </Button>
      {created ? (
        <InviteCreatedModal
          open={open}
          onOpenChange={handleOpenChange}
          invite={created}
          finalFocus={triggerRef}
        />
      ) : (
        <ModalShell
          open={open}
          onOpenChange={handleOpenChange}
          size="sm"
          finalFocus={triggerRef}
          logo={<MailGlassIcon className="size-5 text-muted-foreground" />}
          title={t('invite.trigger')}
          subtitle={t('invite.subtitle')}
        >
          <form
            id="invite-member-form"
            noValidate
            onSubmit={(e) => {
              void onSubmit(e)
            }}
            className="space-y-4"
          >
            <Field>
              <FieldLabel htmlFor="invite-email">
                {t('invite.email')}
              </FieldLabel>
              <Input
                id="invite-email"
                type="email"
                placeholder={t('invite.emailPlaceholder')}
                {...register('email')}
              />
              <FieldError errors={[formState.errors.email]} />
            </Field>

            <RecommendFirstShell
              bare
              label={tRole('invite.roleLabel')}
              advancedOpen={advancedOpen}
              onAdvancedChange={setAdvancedOpen}
              advancedLabel={tRole('invite.advanced')}
              onSubmit={() => undefined}
              recommended={
                <PresetCards
                  ariaLabel={tRole('invite.roleLabel')}
                  className="grid-cols-1 sm:grid-cols-3 lg:grid-cols-3"
                  value={selectedRole}
                  onChange={(id) => {
                    setValue('role', id)
                  }}
                  cards={roleCards}
                />
              }
              advanced={
                <Controller
                  control={control}
                  name="role"
                  render={({ field }) => {
                    const matched = grantableRoles.find(
                      (r) => r.name === field.value,
                    )
                    return (
                      <Field>
                        <FieldLabel htmlFor="invite-role">Role</FieldLabel>
                        <Select
                          value={field.value}
                          onValueChange={field.onChange}
                        >
                          <SelectTrigger id="invite-role" className="w-full">
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {grantableRoles.map((role) => (
                              <SelectItem key={role.name} value={role.name}>
                                {role.name.charAt(0).toUpperCase() +
                                  role.name.slice(1)}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <FieldDescription className="text-xs">
                          {matched?.description}
                        </FieldDescription>
                      </Field>
                    )
                  }}
                />
              }
            />

            {createInvite.isError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>
                  {createInvite.error.message}
                </AlertDescription>
              </Alert>
            ) : null}
          </form>
          <ModalFooter>
            <Button
              type="submit"
              form="invite-member-form"
              disabled={createInvite.isPending}
            >
              {createInvite.isPending ? t('invite.sending') : t('invite.send')}
            </Button>
          </ModalFooter>
        </ModalShell>
      )}
    </>
  )
}
