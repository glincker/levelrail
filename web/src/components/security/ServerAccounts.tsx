import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useHubStepUp } from '../../hooks/useHubStepUp'
import {
  useAccountAction,
  useServerAccounts,
  type AccountAction,
} from '../../queries/serverAccounts'
import { formatDate, formatTime } from '@/lib/formatDate'

// Logins and SSH keys of the server; removals revert unless confirmed.
export function ServerAccounts({ nodeId }: Readonly<{ nodeId: string }>) {
  const { t } = useTranslation('serverAccounts')
  const { data } = useServerAccounts(nodeId)
  const act = useAccountAction(nodeId)
  const [ask, setAsk] = useState<AccountAction | null>(null)
  const stepUp = useHubStepUp('host', (err) =>
    toast.add({
      title: t('failed'),
      description: err instanceof Error ? err.message : String(err),
      type: 'error',
    }),
  )
  if (!data?.supported) return null

  const run = (action: AccountAction) =>
    void stepUp.run(async () => {
      await act.mutateAsync(action)
    })
  const date = (v?: string) => (v ? formatDate(v) : '')

  return (
    <section className="space-y-3 rounded-lg border border-border p-4">
      <h3 className="text-sm font-medium">{t('title')}</h3>
      {data.pending.map((p) => (
        <div
          key={p.id}
          role="alert"
          className="flex flex-wrap items-center gap-3 rounded-md border border-border p-3 text-sm"
        >
          <span className="flex-1">
            {t('pending', {
              name: p.username,
              time: formatTime(p.deadline),
            })}
          </span>
          <Button
            size="sm"
            variant="outline"
            disabled={act.isPending}
            onClick={() => run({ action: 'revert', undo_id: p.id })}
          >
            {t('revert')}
          </Button>
          <Button
            size="sm"
            disabled={act.isPending}
            onClick={() => run({ action: 'confirm', undo_id: p.id })}
          >
            {t('confirm')}
          </Button>
        </div>
      ))}
      <ul className="space-y-3">
        {data.accounts.map((a) => (
          <li key={a.name} className="space-y-1">
            <div className="flex flex-wrap items-center gap-3 text-sm">
              <span className="font-medium">{a.name}</span>
              <span className="flex-1 text-xs text-muted-foreground">
                {[
                  a.admin ? t('admin') : '',
                  t('seen', { date: date(a.first_seen) }),
                ]
                  .filter(Boolean)
                  .join(', ')}
              </span>
              {a.uid === 0 ? null : (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => setAsk({ action: 'lock', username: a.name })}
                >
                  {t('lock')}
                </Button>
              )}
            </div>
            <ul className="space-y-1 pl-4">
              {a.keys.map((k) => (
                <li
                  key={k.fingerprint}
                  className="flex flex-wrap items-center gap-3 text-xs"
                >
                  <span className="min-w-0 flex-1 break-all">
                    {[k.type, k.fingerprint, k.comment]
                      .filter(Boolean)
                      .join(' ')}
                    <span className="text-muted-foreground">
                      {' '}
                      {t('seen', { date: date(k.first_seen) })}
                    </span>
                  </span>
                  <Button
                    size="sm"
                    variant="ghost"
                    onClick={() =>
                      setAsk({
                        action: 'remove_key',
                        username: a.name,
                        fingerprint: k.fingerprint,
                      })
                    }
                  >
                    {t('remove')}
                  </Button>
                </li>
              ))}
            </ul>
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={ask !== null}
        onOpenChange={(open) => (open ? undefined : setAsk(null))}
        title={t(ask?.action === 'lock' ? 'lock' : 'remove')}
        description={t('warning', { name: ask?.username })}
        confirmLabel={t(ask?.action === 'lock' ? 'lock' : 'remove')}
        tone="destructive"
        requireTyped={ask?.username}
        onConfirm={() => {
          if (ask) run(ask)
          setAsk(null)
        }}
      />
      {stepUp.dialog}
    </section>
  )
}

// ref: 52fcf6ae55d7
