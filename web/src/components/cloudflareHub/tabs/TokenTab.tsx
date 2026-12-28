import { Suspense, lazy, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { toast } from '@/components/ui/toast'
import { permissionStatus } from '@/lib/cloudflareHub'
import { formatDateTime } from '@/lib/formatDate'
import {
  useDisconnectCloudflare,
  useRecheckCloudflare,
} from '../../../queries/cloudflareHub'
import { useGrantsMe } from '../../../queries/cloudflareGrants'
import { ConnectForm } from '../ConnectForm'
import { RotateToken } from '../RotateToken'
import type { CloudflareTabProps } from '../tabRegistry'

const ManageTokens = lazy(() => import('../tokens/ManageTokens'))

function Fact({
  label,
  children,
}: Readonly<{ label: string; children: React.ReactNode }>) {
  return (
    <div className="grid gap-0.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm font-medium">{children}</dd>
    </div>
  )
}

export default function TokenTab({ hub, canWrite }: CloudflareTabProps) {
  const { t } = useTranslation('cloudflareHub')
  const recheck = useRecheckCloudflare()
  const disconnect = useDisconnectCloudflare()
  const [err, setErr] = useState<string | null>(null)
  const [replacing, setReplacing] = useState(false)
  // Root only, read from the grants endpoint, never by trying the call.
  const isRoot = useGrantsMe().data?.root === true
  const check = hub.check
  if (!check) return null
  const perms = hub.help.recommended_permissions

  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <dl className="flex flex-wrap gap-x-8 gap-y-3">
          <Fact label={t('type')}>
            {check.token_type
              ? t(check.token_type === 'user' ? 'typeUser' : 'typeAccount')
              : '-'}
          </Fact>
          {check.account_id ? (
            <Fact label={t('account')}>
              <span className="font-mono">{check.account_id}</span>
            </Fact>
          ) : null}
          <Fact label={t('expires')}>
            {check.expires_at
              ? formatDateTime(check.expires_at)
              : t('noExpiry')}
          </Fact>
          {check.not_before ? (
            <Fact label={t('notBefore')}>
              {formatDateTime(check.not_before)}
            </Fact>
          ) : null}
          <Fact label={t('checked')}>{formatDateTime(check.checked_at)}</Fact>
        </dl>
        <div className="flex flex-wrap gap-1.5">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!canWrite || recheck.isPending}
            onClick={() =>
              recheck.mutate(undefined, {
                onSuccess: () =>
                  toast.add({ type: 'success', title: t('rechecked') }),
                onError: (e) => toast.add({ type: 'error', title: e.message }),
              })
            }
          >
            {recheck.isPending ? t('rechecking') : t('recheck')}
          </Button>
          <RotateToken check={check} canWrite={canWrite} />
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!canWrite}
            onClick={() => setReplacing(true)}
          >
            {t('replaceToken')}
          </Button>
          <ConfirmAction
            title={t('disconnectTitle')}
            consequences={[t('disconnectConsequence')]}
            confirmLabel={t('disconnect')}
            pendingLabel={t('disconnecting')}
            pending={disconnect.isPending}
            error={err}
            onOpenChange={() => {
              disconnect.reset()
              setErr(null)
            }}
            onConfirm={(close) =>
              disconnect.mutate(undefined, {
                onSuccess: () => {
                  toast.add({ type: 'success', title: t('disconnected') })
                  close()
                },
                onError: (e) => setErr(e.message),
              })
            }
            trigger={(open) => (
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={!canWrite}
                onClick={open}
              >
                {t('disconnect')}
              </Button>
            )}
          />
        </div>
      </div>
      {replacing ? (
        <ConnectForm
          tokenUrl={hub.help.token_url}
          disabled={!canWrite}
          replacing
          onDone={() => setReplacing(false)}
        />
      ) : null}
      <div className="overflow-x-auto">
        <table className="w-full text-sm">
          <caption className="sr-only">{t('permissionsTitle')}</caption>
          <thead>
            <tr className="text-left text-xs text-muted-foreground">
              <th scope="col" className="pb-2 font-normal">
                {t('permission')}
              </th>
              <th scope="col" className="hidden pb-2 font-normal md:table-cell">
                {t('unlocksColumn')}
              </th>
              <th scope="col" className="pb-2 text-right font-normal">
                {t('status')}
              </th>
            </tr>
          </thead>
          <tbody className="rounded-xl bg-muted/40">
            {perms.map((p) => {
              const st = permissionStatus(p, check)
              return (
                <tr
                  key={p.name}
                  className="transition-colors duration-150 hover:bg-accent motion-reduce:transition-none"
                >
                  <td className="rounded-l-lg px-3 py-2 font-mono text-xs">
                    {p.name}
                    {p.optional ? (
                      <span className="ml-2 font-sans text-muted-foreground">
                        {t('optional')}
                      </span>
                    ) : null}
                  </td>
                  <td className="hidden px-3 py-2 text-xs text-muted-foreground md:table-cell">
                    {p.features
                      .map((f) => t(`features.${f}`, { defaultValue: f }))
                      .join(', ')}
                  </td>
                  <td className="rounded-r-lg px-3 py-2 text-right">
                    <Badge
                      variant={
                        st === 'granted'
                          ? 'success'
                          : st === 'missing'
                            ? 'warning'
                            : 'muted'
                      }
                    >
                      {t(`permState.${st}`)}
                    </Badge>
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
      {check.permissions_readable ? null : (
        <p className="text-xs text-muted-foreground">{t('probeNote')}</p>
      )}
      {isRoot ? (
        <Suspense fallback={null}>
          <ManageTokens perms={perms} accountId={check.account_id} />
        </Suspense>
      ) : null}
    </div>
  )
}

// ref: e65288c0d773
