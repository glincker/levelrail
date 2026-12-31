import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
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
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useAuthUsername } from '../../hooks/useAuthUsername'
import {
  TEAM_ROLES,
  teamMembersQueryOptions,
  useRemoveMember,
  useSetMemberRole,
  useTransferTeam,
  type TeamMemberResource,
  type TeamResource,
  type TeamRole,
} from '../../queries/teams'
import { LoadError } from '../LoadError'
import { ViewAccessAction } from '../access/ViewAccessAction'
import { UserAvatar } from '../UserAvatar'
import { TeamRoleBadge } from './TeamRoleBadge'

function assignable(myRole: TeamResource['role'], root: boolean): TeamRole[] {
  if (root || myRole === 'owner') {
    return TEAM_ROLES
  }
  return myRole === 'admin' ? ['developer', 'viewer'] : []
}

type TeamMembersCardProps = { team: TeamResource; root: boolean }

// Keyed so search, filter and open dialogs never carry over to another team.
export function TeamMembersCard(props: TeamMembersCardProps) {
  return <MembersCard key={props.team.id} {...props} />
}

function MembersCard({ team, root }: TeamMembersCardProps) {
  const { t } = useTranslation('teams')
  const { t: ta } = useTranslation('access')
  const [pendingRole, setPendingRole] = useState<{
    member: TeamMemberResource
    role: TeamRole
  } | null>(null)
  const me = useAuthUsername()
  const membersQuery = useQuery(teamMembersQueryOptions(team.id))
  const members = membersQuery.data ?? []
  const setRole = useSetMemberRole(team.id)
  const remove = useRemoveMember(team.id)
  const transfer = useTransferTeam(team.id)
  const [transferTo, setTransferTo] = useState<TeamMemberResource | null>(null)
  // 'me' means leaving; a member means removing them.
  const [dropping, setDropping] = useState<TeamMemberResource | 'me' | null>(
    null,
  )
  const canManage = team.default
    ? root
    : root || team.role === 'owner' || team.role === 'admin'
  const roles = assignable(team.role, root)
  // The server refuses to remove the last owner, so say so before they try.
  const owners = members.filter((m) => m.role === 'owner')
  const soleOwner =
    owners.length === 1 && owners[0]?.email.toLowerCase() === me?.toLowerCase()
  const [query, setQuery] = useState('')
  const [roleFilter, setRoleFilter] = useState<TeamRole | 'all'>('all')
  const needle = query.trim().toLowerCase()
  const shown = members.filter(
    (m) =>
      (roleFilter === 'all' || m.role === roleFilter) &&
      (needle === '' ||
        m.email.toLowerCase().includes(needle) ||
        (m.display_name ?? '').toLowerCase().includes(needle)),
  )
  const countRole = (r: TeamRole) => members.filter((m) => m.role === r).length

  const report = (
    key:
      | 'members.left'
      | 'members.removed'
      | 'members.roleChanged'
      | 'members.transferred',
  ) => ({
    onSuccess: () => toast.add({ title: t(key), type: 'success' }),
    onError: (e: Error) =>
      toast.add({
        title: t('errors.generic', { message: e.message }),
        type: 'error',
      }),
  })

  const isEditable = (m: TeamMemberResource) =>
    canManage && m.email !== me && roles.includes(m.role)

  const columns: ResponsiveColumn<TeamMemberResource>[] = [
    {
      id: 'email',
      header: t('members.email'),
      primary: true,
      cell: (m) => (
        <span className="flex items-center gap-2">
          <UserAvatar
            userId={m.user_id}
            name={m.display_name || m.email}
            size="xs"
          />
          <span className="font-mono text-xs break-all">{m.email}</span>
        </span>
      ),
    },
    {
      id: 'name',
      header: t('members.name'),
      priority: 3,
      cell: (m) => m.display_name,
    },
    {
      id: 'role',
      header: t('members.role'),
      cell: (m) =>
        isEditable(m) ? (
          <Select
            value={m.role}
            onValueChange={(next) => {
              if (next && next !== m.role) {
                setPendingRole({ member: m, role: next })
              }
            }}
          >
            <SelectTrigger
              size="sm"
              className="w-36"
              aria-label={t('members.roleLabel', { email: m.email })}
            >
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
        ) : (
          <TeamRoleBadge role={m.role} />
        ),
    },
  ]

  return (
    <Card className="pb-0">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between">
        <CardTitle>{t('members.title')}</CardTitle>
        {/* An instance admin can view teams they are not in: nothing to leave there. */}
        {members.some((m) => m.email.toLowerCase() === me?.toLowerCase()) ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              setDropping('me')
            }}
          >
            {t('members.leave')}
          </Button>
        ) : null}
      </CardHeader>
      <CardContent className="px-0 [&_tr>*:first-child]:pl-(--card-spacing) [&_tr>*:last-child]:pr-(--card-spacing)">
        {members.length > 1 ? (
          <div className="flex flex-wrap items-center gap-2 px-(--card-spacing) pb-3">
            <Input
              type="search"
              className="w-full sm:w-64"
              aria-label={t('members.search')}
              placeholder={t('members.search')}
              value={query}
              onChange={(e) => {
                setQuery(e.target.value)
              }}
            />
            <div
              role="group"
              aria-label={t('members.filterLabel')}
              className="flex flex-wrap gap-1"
            >
              {(['all', ...TEAM_ROLES] as const)
                .filter(
                  (r) => r === 'all' || r === roleFilter || countRole(r) > 0,
                )
                .map((r) => (
                  <Button
                    key={r}
                    type="button"
                    variant="outline"
                    size="sm"
                    aria-pressed={roleFilter === r}
                    className="aria-pressed:border-state-accent aria-pressed:bg-state-selected"
                    onClick={() => {
                      setRoleFilter(r)
                    }}
                  >
                    {r === 'all' ? t('members.all') : t(`roles.${r}`)} (
                    {r === 'all' ? members.length : countRole(r)})
                  </Button>
                ))}
            </div>
          </div>
        ) : null}
        {members.length > 0 && shown.length === 0 ? (
          <p
            role="status"
            className="px-(--card-spacing) pb-3 text-sm text-muted-foreground"
          >
            {t('members.noMatch')}
          </p>
        ) : null}
        {membersQuery.isLoadingError ? (
          <div className="px-(--card-spacing) pb-3">
            <LoadError
              error={membersQuery.error}
              onRetry={() => void membersQuery.refetch()}
            />
          </div>
        ) : null}
        <ResponsiveTable
          rows={shown}
          columns={columns}
          getRowId={(m) => m.user_id}
          ariaLabel={t('members.tableLabel')}
          flush
          renderActions={(m) => {
            const editable = isEditable(m)
            const canTransfer =
              team.role === 'owner' && m.email !== me && !team.default
            return (
              <span className="flex items-center gap-1">
                {canManage ? (
                  <ViewAccessAction kind="user" id={m.user_id} name={m.email} />
                ) : null}
                {canTransfer ? (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      setTransferTo(m)
                    }}
                  >
                    {t('members.transfer')}
                  </Button>
                ) : null}
                {editable ? (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      setDropping(m)
                    }}
                  >
                    {t('members.remove')}
                  </Button>
                ) : null}
              </span>
            )
          }}
        />
      </CardContent>
      <ConfirmDialog
        open={pendingRole !== null}
        onOpenChange={(open) => {
          if (!open) setPendingRole(null)
        }}
        title={t('members.roleLabel', {
          email: pendingRole?.member.email ?? '',
        })}
        description={
          pendingRole
            ? `${t(`roles.${pendingRole.member.role}`)} → ${t(`roles.${pendingRole.role}`)}. ${t(`roles.${pendingRole.role}Hint`)}`
            : null
        }
        confirmLabel={ta('userRole.trigger')}
        pending={setRole.isPending}
        onConfirm={() => {
          if (pendingRole === null) return
          const { onSuccess, onError } = report('members.roleChanged')
          setRole.mutate(
            { userId: pendingRole.member.user_id, role: pendingRole.role },
            {
              onSuccess: () => {
                setPendingRole(null)
                onSuccess()
              },
              onError,
            },
          )
        }}
      />
      <ConfirmDialog
        open={dropping !== null}
        onOpenChange={(open) => {
          if (!open) setDropping(null)
        }}
        tone="destructive"
        title={
          dropping === 'me' ? t('members.leave') : t('members.removeTitle')
        }
        description={
          dropping === 'me'
            ? t('members.leaveConfirm')
            : t('members.removeConfirm', { email: dropping?.email ?? '' })
        }
        confirmLabel={
          dropping === 'me' ? t('members.leave') : t('members.remove')
        }
        pending={remove.isPending}
        confirmDisabled={dropping === 'me' && soleOwner}
        consequences={
          dropping === 'me' && soleOwner ? [t('members.lastOwner')] : undefined
        }
        onConfirm={() => {
          if (dropping === null) return
          const leaving = dropping === 'me'
          const { onSuccess, onError } = report(
            leaving ? 'members.left' : 'members.removed',
          )
          remove.mutate(leaving ? 'me' : dropping.user_id, {
            onSuccess: () => {
              setDropping(null)
              onSuccess()
            },
            onError,
          })
        }}
      />
      <ConfirmDialog
        open={transferTo !== null}
        onOpenChange={(open) => {
          if (!open) setTransferTo(null)
        }}
        tone="destructive"
        title={t('members.transferTitle')}
        description={t('members.transferConfirm', {
          email: transferTo?.email ?? '',
        })}
        confirmLabel={t('members.transferTitle')}
        pending={transfer.isPending}
        onConfirm={() => {
          if (transferTo === null) return
          const { onSuccess, onError } = report('members.transferred')
          transfer.mutate(transferTo.user_id, {
            onSuccess: () => {
              setTransferTo(null)
              onSuccess()
            },
            onError,
          })
        }}
      />
    </Card>
  )
}
