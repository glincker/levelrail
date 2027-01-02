import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { LogOutGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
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
import {
  ResponsiveTable,
  type ResponsiveColumn,
} from '@/components/ui/responsive-table'
import { toast } from '@/components/ui/toast'
import { Skeleton } from '@/components/ui/skeleton'
import { LoadError } from '@/components/LoadError'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { useIsRoot } from '../../hooks/useIsRoot'
import { userListQueryOptions } from '../../queries/users'
import { useRevokeTrustedDevice } from '../../queries/signIn'
import {
  type SecuritySessions,
  securitySessionsQueryOptions,
  useRevokeOtherSessions,
  useRevokeSession,
} from '../../queries/securityCenter'
import { formatDateTime } from '@/lib/formatDate'
import { PlatformMark } from '../PlatformMark'
import { platformFromLabel } from '../../lib/clientPlatform'

const SELF = ''

type SessionRow = SecuritySessions['sessions'][number]

function when(iso: string): string {
  return iso ? formatDateTime(new Date(iso)) : ''
}

function AccountPicker({
  value,
  onChange,
}: {
  value: string
  onChange: (id: string) => void
}) {
  const { t } = useTranslation('security')
  const { data: users } = useQuery(userListQueryOptions())
  const label = (id: string) =>
    id === SELF
      ? t('sessions.self')
      : ((users ?? []).find((u) => u.id === id)?.email ?? id)
  return (
    <div className="flex items-center gap-2 text-sm">
      <span className="text-muted-foreground">{t('sessions.viewing')}</span>
      <Select value={value} onValueChange={(v) => onChange(v ?? SELF)}>
        <SelectTrigger className="w-64" aria-label={t('sessions.viewing')}>
          <SelectValue>{(v: string) => label(v)}</SelectValue>
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={SELF}>{t('sessions.self')}</SelectItem>
          {(users ?? []).map((u) => (
            <SelectItem key={u.id} value={u.id}>
              {u.email}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

function SessionsTable({
  data,
  userId,
}: {
  data: SecuritySessions
  userId: string
}) {
  const { t } = useTranslation('security')
  const revoke = useRevokeSession()
  if (data.sessions.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">{t('sessions.empty')}</p>
    )
  }
  const columns: ResponsiveColumn<SessionRow>[] = [
    {
      id: 'browser',
      header: t('sessions.browser'),
      primary: true,
      cell: (s) => (
        <span className="flex items-center gap-2">
          <PlatformMark os={platformFromLabel(s.browser).os} />
          {s.browser}
          {s.current ? (
            <Badge variant="success">{t('sessions.current')}</Badge>
          ) : null}
        </span>
      ),
    },
    {
      id: 'network',
      header: t('sessions.network'),
      priority: 2,
      cell: (s) => <span className="font-mono text-xs">{s.network}</span>,
    },
    {
      id: 'created',
      header: t('sessions.created'),
      priority: 3,
      cell: (s) => <span className="text-xs">{when(s.created_at)}</span>,
    },
    {
      id: 'lastSeen',
      header: t('sessions.lastSeen'),
      cell: (s) => <span className="text-xs">{when(s.last_seen_at)}</span>,
    },
    {
      id: 'expires',
      header: t('sessions.expires'),
      priority: 3,
      cell: (s) => <span className="text-xs">{when(s.expires_at)}</span>,
    },
  ]
  return (
    <ResponsiveTable
      rows={data.sessions}
      columns={columns}
      getRowId={(s) => s.id}
      ariaLabel={t('sessions.tableLabel')}
      flush
      renderActions={(s) =>
        s.current ? null : (
          <ConfirmAction
            trigger={(open) => (
              <Button
                type="button"
                size="sm"
                variant="outline"
                aria-label={t('sessions.revokeAria', { id: s.id })}
                disabled={revoke.isPending}
                onClick={open}
              >
                {t('sessions.revoke')}
              </Button>
            )}
            title={t('sessions.revokeTitle')}
            consequences={[t('sessions.revokeConsequence')]}
            confirmLabel={t('sessions.revoke')}
            pending={revoke.isPending}
            onConfirm={(done) => {
              revoke.mutate(
                { id: s.id, userId },
                {
                  onSuccess: () => {
                    done()
                    toast.add({
                      title: t('sessions.revoked'),
                      type: 'success',
                    })
                  },
                  onError: (e) =>
                    toast.add({
                      title: e.message || t('sessions.revokeError'),
                      type: 'error',
                    }),
                },
              )
            }}
          />
        )
      }
    />
  )
}

function RevokeOthersButton({
  userId,
  self,
}: {
  userId: string
  self: boolean
}) {
  const { t } = useTranslation('security')
  const [open, setOpen] = useState(false)
  const revokeOthers = useRevokeOtherSessions()
  const label = self
    ? t('sessions.revokeOthers')
    : t('sessions.revokeOthersAdmin')
  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => setOpen(true)}
      >
        <LogOutGlassIcon size="1.4em" aria-hidden="true" />
        {label}
      </Button>
      <ModalShell open={open} onOpenChange={setOpen} size="md" focusBody>
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>{t('sessions.confirmTitle')}</DialogTitle>
            <DialogDescription>{t('sessions.confirmBody')}</DialogDescription>
          </ModalHeader>
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => setOpen(false)}
            >
              {t('sessions.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={revokeOthers.isPending}
              onClick={() => {
                revokeOthers.mutate(userId, {
                  onSuccess: (res) => {
                    setOpen(false)
                    toast.add({
                      title: t('sessions.revokeOthersDone', {
                        count: res.revoked,
                      }),
                      type: 'success',
                    })
                  },
                  onError: (e) =>
                    toast.add({
                      title: e.message || t('sessions.revokeError'),
                      type: 'error',
                    }),
                })
              }}
            >
              {t('sessions.confirm')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}

function DevicesAndTokens({ data }: { data: SecuritySessions }) {
  const { t } = useTranslation('security')
  const removeDevice = useRevokeTrustedDevice()
  const qc = useQueryClient()
  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <Card>
        <CardHeader>
          <CardTitle>{t('sessions.devicesTitle')}</CardTitle>
          <CardDescription>{t('sessions.devicesDescription')}</CardDescription>
        </CardHeader>
        <CardContent>
          {data.trusted_devices.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('sessions.devicesEmpty')}
            </p>
          ) : (
            <ul className="divide-y divide-border text-sm">
              {data.trusted_devices.map((d) => (
                <li key={d.id} className="flex items-center gap-3 py-2">
                  <PlatformMark os={platformFromLabel(d.label).os} />
                  <div className="min-w-0 flex-1">
                    <p className="truncate font-medium">
                      {d.label}
                      {d.current ? (
                        <Badge variant="success" className="ml-2">
                          {t('sessions.current')}
                        </Badge>
                      ) : null}
                    </p>
                    <p className="text-xs text-muted-foreground">
                      {d.ip}, {when(d.last_used_at)}
                      {d.expires_at
                        ? `, ${t('sessions.expiresAt', { time: when(d.expires_at) })}`
                        : ''}
                    </p>
                  </div>
                  {data.self ? (
                    <ConfirmAction
                      trigger={(open) => (
                        <Button
                          type="button"
                          size="sm"
                          variant="outline"
                          disabled={removeDevice.isPending}
                          onClick={open}
                        >
                          {t('sessions.deviceRemove')}
                        </Button>
                      )}
                      title={t('sessions.deviceTitle', { device: d.label })}
                      consequences={[t('sessions.deviceConsequence')]}
                      confirmLabel={t('sessions.deviceRemove')}
                      pending={removeDevice.isPending}
                      onConfirm={(done) => {
                        removeDevice.mutate(d.id, {
                          onSuccess: () => {
                            done()
                            void qc.invalidateQueries({
                              queryKey: ['security'],
                            })
                            toast.add({
                              title: t('sessions.deviceRemoved'),
                              type: 'success',
                            })
                          },
                          onError: (e) =>
                            toast.add({ title: e.message, type: 'error' }),
                        })
                      }}
                    />
                  ) : null}
                </li>
              ))}
            </ul>
          )}
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>{t('sessions.tokensTitle')}</CardTitle>
          <CardDescription>{t('sessions.tokensDescription')}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-3">
          {data.tokens.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('sessions.tokensEmpty')}
            </p>
          ) : (
            <ul className="divide-y divide-border text-sm">
              {data.tokens.map((tok) => (
                <li key={tok.id} className="py-2">
                  <p className="font-medium">{tok.name}</p>
                  <p className="text-xs text-muted-foreground">
                    {tok.abilities.join(', ')},{' '}
                    {tok.last_used_at
                      ? t('sessions.usedAgo', { time: when(tok.last_used_at) })
                      : t('sessions.neverUsed')}
                    {', '}
                    {tok.expires_at
                      ? t('sessions.expiresAt', { time: when(tok.expires_at) })
                      : t('sessions.noExpiry')}
                  </p>
                </li>
              ))}
            </ul>
          )}
          <Link
            to="/settings/tokens"
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('sessions.manageTokens')}
          </Link>
        </CardContent>
      </Card>
    </div>
  )
}

export function SessionsPanel() {
  const { t } = useTranslation('security')
  const isRoot = useIsRoot()
  const [userId, setUserId] = useState(SELF)
  const { data, error, isPending, refetch } = useQuery(
    securitySessionsQueryOptions(userId),
  )
  return (
    <div className="space-y-6">
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-start justify-between gap-3">
          <div>
            <CardTitle>{t('sessions.title')}</CardTitle>
            <CardDescription>{t('sessions.description')}</CardDescription>
          </div>
          {data ? (
            <RevokeOthersButton userId={userId} self={data.self} />
          ) : null}
        </CardHeader>
        <CardContent className="space-y-4">
          {isRoot ? (
            <AccountPicker value={userId} onChange={setUserId} />
          ) : null}
          {isPending ? <Skeleton className="h-24 w-full" /> : null}
          {error ? (
            <LoadError error={error} onRetry={() => void refetch()} />
          ) : null}
          {data ? <SessionsTable data={data} userId={userId} /> : null}
        </CardContent>
      </Card>
      {data ? <DevicesAndTokens data={data} /> : null}
    </div>
  )
}
