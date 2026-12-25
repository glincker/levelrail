import { useEffect, useRef, useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  EyeGlassIcon,
  MailGlassIcon,
  RocketGlassIcon,
  ShieldGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Field, FieldLabel } from '@/components/ui/field'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { NO_AUTOFILL } from '../../lib/noAutofill'
import { useEmailStatus } from '../../queries/emailSettings'
import {
  inviteListQueryOptions,
  useCreateInvite,
  useReplaceInvite,
  useRevokeInvite,
  type CreateInviteResponse,
  type InviteResource,
} from '../../queries/invites'
import { roleListQueryOptions } from '../../queries/roles'
import { AuthInput, AuthInputAction } from '../auth/AuthInput'
import type { InviteMail } from '../invite/InviteLinkPanel'
import { InviteResultCard } from '../invite/InviteResultCard'
import { PresetCards } from '../schedule/PresetCards'
import { useOnboardingFlow, type InviteDraft } from './onboardingContext'

const ROLES = [
  { id: 'viewer', Icon: EyeGlassIcon },
  { id: 'operator', Icon: RocketGlassIcon },
  { id: 'admin', Icon: ShieldGlassIcon },
] as const
type RoleId = (typeof ROLES)[number]['id']

const EMAIL = /^\S+@\S+\.\S+$/

/** InviteStep invites one person after another and shows each result in place; the server caps what a role may grant. */
export default function InviteStep() {
  const { t } = useTranslation(['onboarding', 'connectSetup', 'settings'])
  const { draft, setDraft, goTo } = useOnboardingFlow()
  const roles = useQuery(roleListQueryOptions())
  const status = useEmailStatus()
  const list = useQuery({ ...inviteListQueryOptions(), retry: false })
  const create = useCreateInvite()
  const replace = useReplaceInvite()
  const revoke = useRevokeInvite()
  const [email, setEmail] = useState(draft.invite?.email ?? '')
  const [role, setRole] = useState<RoleId>(
    ROLES.find((r) => r.id === draft.invite?.role)?.id ?? 'viewer',
  )
  // Links are shown once by the server, so this run keeps the ones it made.
  const [made, setMade] = useState<InviteDraft['made']>(
    draft.invite?.made ?? [],
  )
  const [latestId, setLatestId] = useState(made[0]?.invite.id)
  const [openId, setOpenId] = useState(latestId)
  const input = useRef<HTMLInputElement>(null)

  // The step unmounts on every move, for example to set up email first.
  useEffect(
    () => setDraft({ invite: { email, role, made } }),
    [email, role, made, setDraft],
  )

  const configured = status.data?.configured === true
  const mailNow: InviteMail = !status.data
    ? 'unknown'
    : configured
      ? 'now'
      : 'none'
  const address = email.trim()
  const valid = EMAIL.test(address)
  // A role this server does not know could not be granted.
  const offered = ROLES.filter(
    (r) =>
      !roles.data?.length || roles.data.some((known) => known.name === r.id),
  )

  const madeOf = (id: string) => made.find((m) => m.invite.id === id)
  const latest = latestId ? madeOf(latestId) : undefined
  const earlier = (list.data ?? made.map((m) => m.invite))
    .filter((i) => i.id !== latestId)
    .sort((a, b) => b.created_at.localeCompare(a.created_at))
  const compact = latest !== undefined || earlier.length > 0
  const clash =
    create.error?.status === 409
      ? earlier.find((i) => i.email === create.variables?.email)
      : undefined
  const problem = create.isError
    ? clash
      ? t('connectSetup:invite.exists', { email: clash.email })
      : create.error.message
    : replace.isError
      ? t(
          replace.error.revoked
            ? 'settings:usersPage.invites.newLinkRevoked'
            : 'settings:usersPage.invites.newLinkFailed',
          { email: replace.variables.email, error: replace.error.message },
        )
      : revoke.error?.message

  const clearProblems = () => {
    create.reset()
    replace.reset()
    revoke.reset()
  }
  const keep = (invite: CreateInviteResponse, replaced?: string) => {
    setMade((all) => [
      { invite, mail: mailNow },
      ...all.filter((m) => m.invite.id !== replaced),
    ])
    setLatestId(invite.id)
    setOpenId(invite.id)
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (!valid || create.isPending) return
    clearProblems()
    create.mutate(
      { email: address, role },
      {
        onSuccess: (invite) => {
          keep(invite)
          setEmail('')
          input.current?.focus()
        },
        onError: () => {
          const open = earlier.find((i) => i.email === address)
          if (open) setOpenId(open.id)
        },
      },
    )
  }

  const setUpEmail = () => {
    setDraft({ returnTo: 'invite' })
    goTo('email')
  }

  const card = (invite: InviteResource) => {
    const known = madeOf(invite.id)
    return (
      <InviteResultCard
        invite={invite}
        link={known?.invite.link}
        mail={known?.mail ?? 'unknown'}
        open={openId === invite.id}
        onOpenChange={(open) => setOpenId(open ? invite.id : undefined)}
        busy={replace.isPending || revoke.isPending}
        onReplace={() => {
          clearProblems()
          replace.mutate(invite, {
            onSuccess: (next) => keep(next, invite.id),
          })
        }}
        onRevoke={() => {
          clearProblems()
          revoke.mutate(invite.id, {
            onSuccess: () => {
              setMade((all) => all.filter((m) => m.invite.id !== invite.id))
              if (latestId === invite.id) setLatestId(undefined)
              input.current?.focus()
            },
          })
        }}
        onSetUpEmail={setUpEmail}
      />
    )
  }

  const pickRole = (id: string) => {
    const next = ROLES.find((r) => r.id === id)
    if (next) setRole(next.id)
  }

  return (
    <div className="space-y-4">
      <form onSubmit={submit} noValidate className="space-y-3">
        <Field>
          <FieldLabel htmlFor="onboarding-invite-email">
            {t('connectSetup:invite.email')}
          </FieldLabel>
          <div className="flex flex-wrap gap-2">
            <div className="min-w-0 flex-1 basis-64">
              <AuthInput
                {...NO_AUTOFILL}
                ref={input}
                id="onboarding-invite-email"
                icon={MailGlassIcon}
                type="email"
                value={email}
                valid={valid}
                placeholder={t('connectSetup:invite.emailPlaceholder')}
                onChange={(e) => {
                  setEmail(e.target.value)
                  create.reset()
                }}
                actions={
                  email === '' ? undefined : (
                    <AuthInputAction
                      icon={XGlassIcon}
                      label={t('field.clear')}
                      onClick={() => setEmail('')}
                    />
                  )
                }
              />
            </div>
            <Button type="submit" disabled={!valid || create.isPending}>
              {configured
                ? t(
                    create.isPending
                      ? 'connectSetup:invite.sending'
                      : 'connectSetup:invite.send',
                  )
                : t(
                    create.isPending
                      ? 'connectSetup:invite.creatingLink'
                      : 'connectSetup:invite.createLink',
                  )}
            </Button>
          </div>
        </Field>
        {mailNow === 'none' && !latest ? (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted-foreground">
            <span>{t('connectSetup:invite.linkOnly')}</span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={setUpEmail}
            >
              {t('connectSetup:invite.created.mail.setup')}
            </Button>
          </div>
        ) : null}
        {problem ? (
          <p role="alert" className="text-sm text-destructive">
            {problem}
          </p>
        ) : null}
        {compact ? (
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
            <SegmentedControl
              aria-label={t('connectSetup:invite.roleLabel')}
              value={role}
              onValueChange={pickRole}
              options={offered.map(({ id }) => ({
                value: id,
                label: t(`connectSetup:invite.roles.${id}.label`),
              }))}
            />
            <span className="text-sm text-muted-foreground">
              {t(`connectSetup:invite.roles.${role}.caption`)}
            </span>
          </div>
        ) : (
          <PresetCards
            ariaLabel={t('connectSetup:invite.roleLabel')}
            className="grid-cols-1 gap-3 sm:grid-cols-3 lg:grid-cols-3"
            value={role}
            onChange={pickRole}
            cards={offered.map(({ id, Icon }) => ({
              id,
              icon: <Icon className="size-6" />,
              label: t(`connectSetup:invite.roles.${id}.label`),
              caption: t(`connectSetup:invite.roles.${id}.caption`),
            }))}
          />
        )}
      </form>
      {latest ? <div key={latest.invite.id}>{card(latest.invite)}</div> : null}
      {list.isError ? (
        <div
          role="alert"
          className="flex flex-wrap items-center gap-3 text-sm text-muted-foreground"
        >
          {t('invite.listError')}
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void list.refetch()}
          >
            {t('errors.retry')}
          </Button>
        </div>
      ) : null}
      {earlier.length > 0 ? (
        <section aria-label={t('invite.pending')} className="space-y-2">
          <h3 className="text-sm font-medium text-muted-foreground">
            {t('invite.pending')}
          </h3>
          <ul className="space-y-1.5">
            {earlier.map((i) => (
              <li key={i.id}>{card(i)}</li>
            ))}
          </ul>
        </section>
      ) : null}
    </div>
  )
}

// ref: da1a93d0019c
