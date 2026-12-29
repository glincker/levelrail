import { Suspense, lazy, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  DownloadGlassIcon,
  EllipsisGlassIcon,
  IdCardLanyardGlassIcon,
  KeyGlassIcon,
  PencilGlassIcon,
  TrashGlassIcon,
  UserGlassIcon,
  UsersGlassIcon,
} from '@thesvg/ui-react'
import { formatDate } from '../lib/format'
import { downloadCsv } from '../lib/csvExport'
import { Badge } from './ui/badge'
import { Input } from './ui/input'
import {
  USER_EXPORT_COLUMNS,
  USER_STATES,
  countUsers,
  filterUsers,
  userExportRows,
  type UserState,
} from './access/userFilter'
import { Button } from './ui/button'
import { ConfirmDialog } from './ui/confirm-dialog'
import { DataListRow } from './ui/data-list-row'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from './ui/dropdown-menu'
import { EmptyState } from './ui/empty-state'
import { SectionCard } from './ui/section-card'
import { toast } from './ui/toast'
import { ResetTwoFactorDialog } from './ResetTwoFactorDialog'
import { RequirePasswordChangeDialog } from './RequirePasswordChangeDialog'
import { EditUserAbilitiesDialog } from './EditUserAbilitiesDialog'
import { UserRoleDialog } from './access/UserRoleDialog'
import { useExperimentalFeatures } from '../hooks/useExperimental'
import { useIsRoot } from '../hooks/useIsRoot'
import { isFeatureVisible } from '../lib/experimental'
import { useAuthUsername } from '../hooks/useAuthUsername'
import { ABILITY_BADGE_VARIANT } from '../types/token'
import { useEnableUser } from '../queries/userOffboarding'
import type { UserResource } from '../queries/users'
import { formatDateTime } from '@/lib/formatDate'

const OffboardUserDialog = lazy(() => import('./access/OffboardUserDialog'))

type UserDialog = 'role' | 'abilities' | 'password' | 'twofactor' | 'enable'

export function UserTable({ users }: { users: UserResource[] }) {
  const { t } = useTranslation('settings')
  // Client-side "who am I" only decides which controls render; the server
  // enforces the real self-lockout rule on PUT .../abilities.
  const ownEmail = useAuthUsername()
  const { t: ta } = useTranslation('access')
  const [query, setQuery] = useState('')
  const [state, setState] = useState<UserState>('all')
  // Held here, not in the row: the row leaves the list before the result is read.
  const [leaving, setLeaving] = useState<UserResource | null>(null)
  const shown = filterUsers(users, query, state)

  if (users.length === 0) {
    return (
      <EmptyState
        icon={<UserGlassIcon className="size-6" />}
        title={t('usersPage.empty.title')}
        description={t('usersPage.empty.body')}
      />
    )
  }

  return (
    <SectionCard
      icon={<UsersGlassIcon className="size-5" />}
      title={t('usersPage.table.label')}
      actions={
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={shown.length === 0}
          onClick={() => {
            downloadCsv(
              'users.csv',
              userExportRows(
                shown,
                USER_EXPORT_COLUMNS.map((c) => ta(`userExport.columns.${c}`)),
                { yes: ta('userExport.yes'), no: ta('userExport.no') },
              ),
            )
          }}
        >
          <DownloadGlassIcon size="1.4em" aria-hidden="true" />
          {ta('userExport.button')}
        </Button>
      }
    >
      {users.length > 1 ? (
        <div className="flex flex-wrap items-center gap-2 pb-3">
          <Input
            type="search"
            className="w-full sm:w-64"
            aria-label={ta('userFilter.search')}
            placeholder={ta('userFilter.search')}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
            }}
          />
          <div
            role="group"
            aria-label={ta('userFilter.label')}
            className="flex flex-wrap gap-1"
          >
            {USER_STATES.filter(
              (s) => s === 'all' || s === state || countUsers(users, s) > 0,
            ).map((s) => (
              <Button
                key={s}
                type="button"
                variant="outline"
                size="sm"
                aria-pressed={state === s}
                className="aria-pressed:border-state-accent aria-pressed:bg-state-selected"
                onClick={() => {
                  setState(s)
                }}
              >
                {ta(`userFilter.states.${s}`)} ({countUsers(users, s)})
              </Button>
            ))}
          </div>
        </div>
      ) : null}
      {shown.length === 0 ? (
        <p role="status" className="py-4 text-sm text-muted-foreground">
          {ta('userFilter.noMatch')}
        </p>
      ) : null}
      <ul aria-label={t('usersPage.table.label')}>
        {shown.map((user) => (
          <UserRow
            key={user.id}
            user={user}
            isSelf={ownEmail !== null && ownEmail === user.email}
            onRemove={() => {
              setLeaving(user)
            }}
          />
        ))}
      </ul>
      {leaving ? (
        <Suspense fallback={null}>
          <OffboardUserDialog
            key={leaving.id}
            user={leaving}
            onClose={() => {
              setLeaving(null)
            }}
          />
        </Suspense>
      ) : null}
    </SectionCard>
  )
}

function UserRow({
  user,
  isSelf,
  onRemove,
}: {
  user: UserResource
  isSelf: boolean
  onRemove: () => void
}) {
  const { t } = useTranslation('settings')
  const { t: ta } = useTranslation('access')
  const isRoot = useIsRoot()
  const features = useExperimentalFeatures()
  const canAssignRoles = isRoot && isFeatureVisible('access-roles', features)
  const canRequirePassword =
    isRoot && (user.has_password || user.must_change_password)
  const canEnable = isRoot && user.disabled && !isSelf
  const enable = useEnableUser()
  const [dialog, setDialog] = useState<UserDialog | null>(null)

  function dialogProps(kind: UserDialog) {
    return {
      open: dialog === kind,
      onOpenChange: (open: boolean) => {
        setDialog(open ? kind : null)
      },
    }
  }

  const methods = [...user.providers]
  if (user.has_password) {
    methods.push(t('usersPage.table.password'))
  }
  const subtitle = [
    user.display_name,
    methods.length > 0 ? methods.join(', ') : t('usersPage.table.noMethod'),
    `${ta('userExport.columns.lastSignIn')}: ${
      user.last_login_at
        ? formatDateTime(new Date(user.last_login_at))
        : t('usersPage.table.never')
    }`,
  ]
    .filter(Boolean)
    .join(' · ')

  return (
    <>
      <DataListRow
        leading={<UserGlassIcon className="size-5" />}
        wrapStatus
        title={user.email}
        subtitle={subtitle}
        status={
          <div className="flex flex-wrap items-center gap-1 sm:justify-end">
            {user.is_first_user ? (
              <Badge variant="outline">{t('usersPage.table.firstUser')}</Badge>
            ) : null}
            {isSelf ? (
              <Badge variant="muted">{t('usersPage.table.you')}</Badge>
            ) : null}
            {user.disabled ? (
              <Badge variant="destructive">
                {t('usersPage.table.disabled')}
              </Badge>
            ) : null}
            {user.must_change_password ? (
              <Badge variant="outline">
                {t('usersPage.table.mustChangePassword')}
              </Badge>
            ) : null}
            {user.role ? (
              <Badge
                variant={user.role === 'admin' ? 'destructive' : 'outline'}
              >
                {user.role.charAt(0).toUpperCase() + user.role.slice(1)}
              </Badge>
            ) : (
              <Badge variant="muted">{t('usersPage.table.custom')}</Badge>
            )}
            {user.role_expires_at ? (
              <Badge variant="outline">
                {ta('userRole.until', {
                  time: formatDate(user.role_expires_at, ''),
                })}
              </Badge>
            ) : null}
            {user.abilities.map((ability) => (
              <Badge key={ability} variant={ABILITY_BADGE_VARIANT[ability]}>
                {ability}
              </Badge>
            ))}
          </div>
        }
        // Every row action is root only on the server.
        menu={
          isRoot ? (
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    aria-label={t('usersPage.table.rowActions', {
                      email: user.email,
                    })}
                  />
                }
              >
                <EllipsisGlassIcon size="1.4em" />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {!isSelf && canAssignRoles ? (
                  <DropdownMenuItem
                    onClick={() => {
                      setDialog('role')
                    }}
                  >
                    <IdCardLanyardGlassIcon size="1.4em" />
                    {ta('userRole.trigger')}
                  </DropdownMenuItem>
                ) : null}
                <DropdownMenuItem
                  disabled={isSelf}
                  onClick={() => {
                    setDialog('abilities')
                  }}
                >
                  <PencilGlassIcon size="1.4em" />
                  {t('usersPage.table.editAbilities')}
                </DropdownMenuItem>
                {isSelf ? (
                  <p className="max-w-48 px-2 pb-1 text-xs text-muted-foreground">
                    {t('usersPage.table.selfEditHint')}
                  </p>
                ) : null}
                {!isSelf && canRequirePassword ? (
                  <DropdownMenuItem
                    onClick={() => {
                      setDialog('password')
                    }}
                  >
                    <KeyGlassIcon size="1.4em" />
                    {user.must_change_password
                      ? t('usersPage.passwordChange.clear')
                      : t('usersPage.passwordChange.require')}
                  </DropdownMenuItem>
                ) : null}
                {!isSelf ? (
                  <DropdownMenuItem
                    onClick={() => {
                      setDialog('twofactor')
                    }}
                  >
                    <KeyGlassIcon size="1.4em" />
                    {t('usersPage.twoFactorReset.title')}
                  </DropdownMenuItem>
                ) : null}
                {canEnable ? (
                  <DropdownMenuItem
                    onClick={() => {
                      setDialog('enable')
                    }}
                  >
                    <CircleCheckGlassIcon size="1.4em" />
                    {ta('offboarding.enable.action')}
                  </DropdownMenuItem>
                ) : null}
                <DropdownMenuItem
                  className="text-destructive"
                  onClick={onRemove}
                >
                  <TrashGlassIcon size="1.4em" />
                  {t('usersPage.table.remove')}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          ) : undefined
        }
      />
      {canEnable ? (
        <ConfirmDialog
          open={dialog === 'enable'}
          onOpenChange={(open) => {
            setDialog(open ? 'enable' : null)
            if (!open) enable.reset()
          }}
          title={ta('offboarding.enable.title', { email: user.email })}
          description={ta('offboarding.enable.body')}
          confirmLabel={ta('offboarding.enable.confirm')}
          pendingLabel={ta('offboarding.enable.running')}
          cancelLabel={ta('offboarding.enable.cancel')}
          pending={enable.isPending}
          error={enable.error?.message}
          onConfirm={() => {
            enable.mutate(user.id, {
              onSuccess: () => {
                setDialog(null)
                toast.add({
                  title: ta('offboarding.enable.done', { email: user.email }),
                  type: 'success',
                })
              },
            })
          }}
        />
      ) : null}
      {!isSelf && canAssignRoles ? (
        <UserRoleDialog user={user} controlled={dialogProps('role')} />
      ) : null}
      {!isSelf ? (
        <EditUserAbilitiesDialog
          user={user}
          controlled={dialogProps('abilities')}
        />
      ) : null}
      {!isSelf && canRequirePassword ? (
        <RequirePasswordChangeDialog
          user={user}
          controlled={dialogProps('password')}
        />
      ) : null}
      {!isSelf ? (
        <ResetTwoFactorDialog
          user={user}
          controlled={dialogProps('twofactor')}
        />
      ) : null}
    </>
  )
}
