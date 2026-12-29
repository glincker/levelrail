import { CopyButton } from '@/components/ui/copy-button'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast } from '@/components/ui/toast'
import { useProjectScope } from '../../lib/projectScope'
import { projectListQueryOptions } from '../../queries/projects'
import {
  teamInvitesQueryOptions,
  useCreateTeamInvite,
  useRevokeTeamInvite,
  type TeamInviteResource,
  type TeamResource,
  type TeamRole,
} from '../../queries/teams'
import { LoadError } from '../LoadError'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { serverUrl, useServerBase } from '../../lib/serverAddress'
import { formatDateTime } from '@/lib/formatDate'

function inviteRoles(myRole: TeamResource['role'], root: boolean): TeamRole[] {
  return root || myRole === 'owner'
    ? ['admin', 'developer', 'viewer']
    : ['developer', 'viewer']
}

// Only lifetimes shorter than the server default are offered; empty keeps the default.
const EXPIRY_HOURS = ['24', '72', '168'] as const

// Fields the server sends that the shared type does not list.
type Invite = TeamInviteResource & {
  project_ids?: string[]
  email_queued?: boolean
}

// A replacement never outlives what the original invite was given.
function lifetimeHours(inv: Invite): number | undefined {
  const ms = Date.parse(inv.expires_at) - Date.parse(inv.created_at)
  return ms > 0 ? Math.max(1, Math.round(ms / 3_600_000)) : undefined
}

type TeamInvitesCardProps = { team: TeamResource; root: boolean }

// Keyed so a one time link or picked projects never carry over to another team.
export function TeamInvitesCard(props: TeamInvitesCardProps) {
  return <InvitesCard key={props.team.id} {...props} />
}

function InvitesCard({ team, root }: TeamInvitesCardProps) {
  const { base } = useServerBase()
  const { t } = useTranslation('teams')
  const invitesQuery = useQuery(teamInvitesQueryOptions(team.id, true))
  const invites = invitesQuery.data ?? []
  const create = useCreateTeamInvite(team.id)
  const revoke = useRevokeTeamInvite(team.id)
  const roles = inviteRoles(team.role, root)
  const [email, setEmail] = useState('')
  const [role, setRole] = useState<TeamRole>('developer')
  const [hours, setHours] = useState('')
  const scopedProject = useProjectScope()
  const { data: allProjects = [] } = useQuery(projectListQueryOptions())
  const teamProjects = allProjects.filter((p) => p.org_id === team.id)
  const [picked, setPicked] = useState<string[] | null>(null)
  // Prefilled with the project the shell is scoped to, when it belongs to this team.
  const selected =
    picked ??
    teamProjects.filter((p) => p.id === scopedProject).map((p) => p.id)
  const [fresh, setFresh] = useState<Invite | null>(null)
  const link = fresh ? serverUrl(base, fresh.link ?? '') : ''
  const [revoking, setRevoking] = useState<TeamInviteResource | null>(null)
  const [renewing, setRenewing] = useState<Invite | null>(null)

  const fail = (e: Error) =>
    toast.add({
      title: t('errors.generic', { message: e.message }),
      type: 'error',
    })

  // The link is shown once, so a new one means a new invite with the same terms.
  async function renew(inv: Invite) {
    let revoked = false
    try {
      if (inv.status === 'pending') {
        await revoke.mutateAsync(inv.id)
        revoked = true
      }
      const next = await create.mutateAsync({
        email: inv.email,
        role: inv.role,
        expires_in_hours: lifetimeHours(inv),
        project_ids: inv.project_ids,
      })
      setFresh(next)
      toast.add({ title: t('invites.created'), type: 'success' })
    } catch (e) {
      const message = (e as Error).message
      toast.add({
        title: t(revoked ? 'invites.renewFailed' : 'errors.generic', {
          message,
        }),
        type: 'error',
      })
    } finally {
      setRenewing(null)
    }
  }

  const columns: ResponsiveColumn<TeamInviteResource>[] = [
    {
      id: 'email',
      header: t('invites.email'),
      primary: true,
      cell: (inv) => (
        <span className="font-mono text-xs break-all">
          {inv.email || t('invites.link')}
        </span>
      ),
    },
    {
      id: 'role',
      header: t('invites.role'),
      priority: 2,
      cell: (inv) => t(`roles.${inv.role}`),
    },
    {
      id: 'status',
      header: t('invites.statusHeader'),
      cell: (inv) => (
        <span className="text-xs text-muted-foreground">
          {t(`invites.status.${inv.status}`)}
        </span>
      ),
    },
    {
      id: 'expires',
      header: t('invites.expiresHeader'),
      priority: 2,
      cell: (inv) =>
        // A used or revoked link has nothing left to expire.
        inv.status === 'pending' || inv.status === 'expired' ? (
          <span className="text-xs text-muted-foreground">
            {formatDateTime(inv.expires_at, {
              dateStyle: 'medium',
              timeStyle: 'short',
            })}
          </span>
        ) : null,
    },
  ]

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('invites.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <form
          className="grid gap-3 sm:grid-cols-[1fr_10rem_10rem_auto] sm:items-end"
          onSubmit={(e) => {
            e.preventDefault()
            const n = Number.parseInt(hours, 10)
            create.mutate(
              {
                email: email.trim(),
                role,
                expires_in_hours: Number.isNaN(n) ? undefined : n,
                project_ids: selected.length > 0 ? selected : undefined,
              },
              {
                onSuccess: (inv) => {
                  setFresh(inv)
                  setEmail('')
                  toast.add({ title: t('invites.created'), type: 'success' })
                },
                onError: fail,
              },
            )
          }}
        >
          <Field>
            <FieldLabel htmlFor="invite-email">{t('invites.email')}</FieldLabel>
            <Input
              id="invite-email"
              type="email"
              value={email}
              onChange={(e) => {
                setEmail(e.target.value)
              }}
            />
            <FieldDescription className="text-xs">
              {t('invites.emailHint')}
            </FieldDescription>
          </Field>
          <Field>
            <FieldLabel htmlFor="invite-role">{t('invites.role')}</FieldLabel>
            <Select
              value={role}
              onValueChange={(next) => {
                if (next) setRole(next)
              }}
            >
              <SelectTrigger id="invite-role" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {roles.map((r) => (
                  <SelectItem key={r} value={r}>
                    {t(`roles.${r}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field>
            <FieldLabel htmlFor="invite-hours">
              {t('invites.expires')}
            </FieldLabel>
            <Select
              value={hours === '' ? 'default' : hours}
              onValueChange={(next) => {
                setHours(!next || next === 'default' ? '' : next)
              }}
            >
              <SelectTrigger id="invite-hours" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="default">
                  {t('invites.expiryDefault')}
                </SelectItem>
                {EXPIRY_HOURS.map((h) => (
                  <SelectItem key={h} value={h}>
                    {t(`invites.expiry.h${h}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Button type="submit" disabled={create.isPending}>
            {t('invites.submit')}
          </Button>
          <p className="text-xs text-muted-foreground sm:col-span-full">
            {t(`roles.${role}`)}: {t(`roles.${role}Hint`)}
          </p>
          {teamProjects.length > 0 && (
            <fieldset className="flex flex-wrap items-center gap-x-4 gap-y-1 sm:col-span-full">
              <legend className="mb-1 text-xs font-medium text-muted-foreground">
                {t('invites.projects')}
              </legend>
              {teamProjects.map((p) => (
                <label key={p.id} className="flex items-center gap-1.5 text-sm">
                  <Checkbox
                    checked={selected.includes(p.id)}
                    onCheckedChange={(on) => {
                      setPicked(
                        on
                          ? [...selected, p.id]
                          : selected.filter((id) => id !== p.id),
                      )
                    }}
                  />
                  {p.name}
                </label>
              ))}
            </fieldset>
          )}
        </form>
        {link !== '' && (
          <div className="space-y-1">
            <div className="flex items-center gap-2 rounded-md bg-muted/50 px-3 py-2">
              <TruncatedText
                as="code"
                text={link}
                className="flex-1 truncate text-xs"
              />
              <CopyButton value={link}>{t('invites.copy')}</CopyButton>
            </div>
            <p role="status" className="text-xs text-muted-foreground">
              {fresh?.email_queued
                ? t('invites.emailed', { email: fresh.email })
                : t('invites.sendYourself')}
            </p>
          </div>
        )}
        {invitesQuery.isLoadingError ? (
          <LoadError
            error={invitesQuery.error}
            onRetry={() => void invitesQuery.refetch()}
          />
        ) : invites.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('invites.empty')}</p>
        ) : (
          <ResponsiveTable
            rows={invites}
            columns={columns}
            getRowId={(inv) => inv.id}
            ariaLabel={t('invites.tableLabel')}
            flush
            renderActions={(inv) => (
              <span className="flex items-center gap-1">
                {/* Only for roles this person could invite themselves. */}
                {(inv.status === 'pending' || inv.status === 'expired') &&
                roles.includes(inv.role) ? (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={create.isPending || revoke.isPending}
                    onClick={() => {
                      if (inv.status === 'pending') setRenewing(inv)
                      else void renew(inv)
                    }}
                  >
                    {t('invites.newLink')}
                  </Button>
                ) : null}
                {inv.status === 'pending' ? (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      setRevoking(inv)
                    }}
                  >
                    {t('invites.revoke')}
                  </Button>
                ) : null}
              </span>
            )}
          />
        )}
      </CardContent>
      <ConfirmDialog
        open={renewing !== null}
        onOpenChange={(open) => {
          if (!open) setRenewing(null)
        }}
        title={t('invites.renewTitle')}
        description={t('invites.renewBody', {
          email: renewing?.email || t('invites.link'),
        })}
        confirmLabel={t('invites.newLink')}
        pending={revoke.isPending || create.isPending}
        onConfirm={() => {
          if (renewing !== null) void renew(renewing)
        }}
      />
      <ConfirmDialog
        open={revoking !== null}
        onOpenChange={(open) => {
          if (!open) setRevoking(null)
        }}
        tone="destructive"
        title={t('invites.revokeTitle')}
        description={t('invites.revokeBody', {
          email: revoking?.email || t('invites.link'),
        })}
        confirmLabel={t('invites.revoke')}
        pending={revoke.isPending}
        onConfirm={() => {
          if (revoking === null) return
          revoke.mutate(revoking.id, {
            onSuccess: () => {
              setRevoking(null)
              toast.add({ title: t('invites.revoked'), type: 'success' })
            },
            onError: fail,
          })
        }}
      />
    </Card>
  )
}
