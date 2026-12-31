import { lazy, Suspense, useRef, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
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
import { WhyDisabled } from './WhyDisabled'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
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
import { NO_AUTOFILL } from '../lib/noAutofill'
import { PresetCards, type PresetCard } from './schedule/PresetCards'
import { RecommendFirstShell } from './schedule/RecommendFirstShell'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { inviteListQueryOptions, useCreateInvite } from '../queries/invites'
import { userListQueryOptions } from '../queries/users'
import { parseInviteList, splitKnown } from '../lib/inviteList'
import type { InviteBatch } from './invite/InviteResultsModal'
import { useRoles, type RoleResource } from '../queries/roles'
import { useExperimentalFeatures } from '../hooks/useExperimental'
import { isFeatureVisible } from '../lib/experimental'
import { hasAbility } from '../types/token'
import type { Ability } from '../types/token'
import type { CreateInviteResponse } from '../queries/invites'
import { InviteCreatedModal } from './invite/InviteCreatedModal'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'

const InviteResultsModal = lazy(() =>
  import('./invite/InviteResultsModal').then((m) => ({
    default: m.InviteResultsModal,
  })),
)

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
    .min(1, 'Email is required')
    .refine(
      (v) => parseInviteList(v).addresses.length > 0,
      'Enter a valid email',
    ),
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
  const { t: tp } = useTranslation('panelCopy')
  const [open, setOpen] = useState(defaultOpen)
  const [created, setCreated] = useState<CreateInviteResponse | null>(null)
  const [batch, setBatch] = useState<InviteBatch | null>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const { t: ta } = useTranslation('access')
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
  const list = parseInviteList(watch('email'))
  // One address keeps the single invite flow; anything more is a batch.
  const many =
    list.addresses.length > 1 ||
    (list.addresses.length === 1 && list.rejected.length > 0)
  const users = useQuery({ ...userListQueryOptions(), enabled: open && many })
  const invites = useQuery({
    ...inviteListQueryOptions(),
    enabled: open && many,
  })
  const known = splitKnown(
    list.addresses,
    (users.data ?? []).map((u) => u.email),
    invites.data ?? [],
  )
  const looking = many && (users.isLoading || invites.isLoading)
  const admins = grantableRoles
    .find((r) => r.name === selectedRole)
    ?.abilities.includes('root')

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
    if (many) {
      if (looking || known.send.length === 0) return
      setBatch({ ...known, rejected: list.rejected, role: values.role })
      handleOpenChange(false)
      return
    }
    createInvite.mutate(
      { email: list.addresses[0] ?? '', role: values.role },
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
              <Textarea
                {...NO_AUTOFILL}
                id="invite-email"
                inputMode="email"
                autoComplete="off"
                spellCheck={false}
                rows={2}
                aria-describedby="invite-email-hint"
                placeholder={t('invite.emailPlaceholder')}
                {...register('email')}
                onKeyDown={(e) => {
                  // Enter still sends, as it did with a one line field.
                  if (e.key !== 'Enter' || e.shiftKey) return
                  if (e.nativeEvent.isComposing) return
                  e.preventDefault()
                  void onSubmit()
                }}
              />
              <FieldDescription id="invite-email-hint" className="text-xs">
                {ta('inviteMany.hint')}
              </FieldDescription>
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
                        <FieldLabel htmlFor="invite-role">
                          {tp('more.role')}
                        </FieldLabel>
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

            {many ? (
              <div role="status" className="space-y-1 break-all">
                <p>{ta('inviteMany.roleForAll', { role: selectedRole })}</p>
                {list.rejected.map((r, i) => (
                  <p key={i} className="text-tone-warning">
                    {ta('inviteMany.rejected', {
                      line: r.line,
                      text: r.text,
                    })}
                  </p>
                ))}
                {list.duplicates.length > 0 ? (
                  <p className="text-muted-foreground">
                    {ta('inviteMany.duplicates', {
                      list: list.duplicates.join(', '),
                    })}
                  </p>
                ) : null}
                {known.members.length > 0 ? (
                  <p className="text-muted-foreground">
                    {ta('inviteMany.members', {
                      list: known.members.join(', '),
                    })}
                  </p>
                ) : null}
                {known.invited.length > 0 ? (
                  <p className="text-muted-foreground">
                    {ta('inviteMany.pending', {
                      list: known.invited.join(', '),
                    })}
                  </p>
                ) : null}
                {users.isError || invites.isError ? (
                  <p className="text-tone-warning">
                    {ta('inviteMany.unchecked')}
                  </p>
                ) : null}
              </div>
            ) : null}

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
          <ModalFooter
            status={
              <WhyDisabled
                reasons={[
                  many && looking && 'loading',
                  many && !looking && known.send.length === 0 && 'recipients',
                ]}
              />
            }
          >
            <Button
              type="submit"
              form="invite-member-form"
              disabled={
                createInvite.isPending ||
                (many && (looking || known.send.length === 0))
              }
            >
              {createInvite.isPending
                ? t('invite.sending')
                : many
                  ? ta(
                      admins
                        ? 'inviteMany.sendAdmins'
                        : 'inviteMany.sendPeople',
                      { count: known.send.length },
                    )
                  : t('invite.send')}
            </Button>
          </ModalFooter>
        </ModalShell>
      )}
      {batch ? (
        <Suspense fallback={null}>
          <InviteResultsModal
            batch={batch}
            onClose={() => setBatch(null)}
            onCreated={onCreated}
            finalFocus={triggerRef}
          />
        </Suspense>
      ) : null}
    </>
  )
}
