import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { formatRelativeTime } from '@/lib/relativeTime'
import {
  useDeleteInboxHook,
  useInboxHooks,
  useSetInboxHookEnabled,
  useTestInboxHook,
  type InboxHook,
} from '../queries/webhookInbox'
import { LoadError } from './LoadError'
import { CreateInboxHookDialog } from './webhookInbox/CreateInboxHookDialog'
import { InboxDeliveries } from './webhookInbox/InboxDeliveries'
import { InboxSecretDialog } from './webhookInbox/InboxSecretDialog'
import { InboxTargetPathDialog } from './webhookInbox/InboxTargetPathDialog'

export function WebhookInboxCard({ appName }: { appName: string }) {
  const { t } = useTranslation('webhookInbox')
  const hooks = useInboxHooks(appName)
  const setEnabled = useSetInboxHookEnabled(appName)
  const remove = useDeleteInboxHook(appName)
  const [creating, setCreating] = useState(false)
  const test = useTestInboxHook(appName)
  const [testing, setTesting] = useState<InboxHook | null>(null)
  const [pathing, setPathing] = useState<InboxHook | null>(null)
  const [open, setOpen] = useState<string | null>(null)
  const [rekeying, setRekeying] = useState<InboxHook | null>(null)
  const [deleting, setDeleting] = useState<InboxHook | null>(null)
  const fail = (err: Error) =>
    toast.add({ title: t('failed'), description: err.message, type: 'error' })

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
        <CardDescription>{t('description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        {hooks.isError ? (
          <LoadError error={hooks.error} onRetry={() => void hooks.refetch()} />
        ) : hooks.data?.length === 0 ? (
          <div className="space-y-1 text-sm text-muted-foreground">
            <p className="font-medium text-foreground">{t('empty.title')}</p>
            <p>{t('empty.turnOn')}</p>
            <p>{t('empty.url')}</p>
            <Link
              to="/settings/security-runtime"
              search={{ q: 'webhook_inbox.enabled' }}
              className="underline underline-offset-4"
            >
              {t('empty.openSetting')}
            </Link>
          </div>
        ) : null}
        <ul className="space-y-3">
          {(hooks.data ?? []).map((h) => (
            <li key={h.id} className="space-y-2 rounded-md border p-3">
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium">{h.name}</span>
                <Badge variant="outline">{t(`mode.${h.mode}`)}</Badge>
                <span className="font-mono text-xs">{h.target_path}</span>
                {h.enabled ? null : (
                  <Badge variant="destructive">{t('disabled')}</Badge>
                )}
                <div className="ml-auto flex flex-wrap gap-2">
                  <Button
                    variant="outline"
                    size="sm"
                    aria-expanded={open === h.id}
                    onClick={() => {
                      setOpen(open === h.id ? null : h.id)
                    }}
                  >
                    {t('deliveries.show')}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={!h.enabled || test.isPending}
                    onClick={() => {
                      setTesting(h)
                    }}
                  >
                    {t('test.send')}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setPathing(h)
                    }}
                  >
                    {t('path.change')}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    disabled={setEnabled.isPending}
                    onClick={() => {
                      setEnabled.mutate(
                        { id: h.id, enabled: !h.enabled },
                        { onError: fail },
                      )
                    }}
                  >
                    {t(h.enabled ? 'disable' : 'enable')}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setRekeying(h)
                    }}
                  >
                    {t('secret.change')}
                  </Button>
                  <Button
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setDeleting(h)
                    }}
                  >
                    {t('delete')}
                  </Button>
                </div>
              </div>
              {h.last_refusal ? (
                <p className="text-xs text-destructive">
                  {t('refusal.line', {
                    reason: t(`refusal.reason.${h.last_refusal.reason}`, {
                      defaultValue: h.last_refusal.reason,
                    }),
                    count: h.last_refusal.count,
                    when: formatRelativeTime(h.last_refusal.at),
                  })}
                </p>
              ) : null}
              {open === h.id ? (
                <InboxDeliveries appName={appName} hookId={h.id} />
              ) : null}
            </li>
          ))}
        </ul>
        <Button
          onClick={() => {
            setCreating(true)
          }}
        >
          {t('create.open')}
        </Button>
      </CardContent>
      {creating ? (
        <CreateInboxHookDialog
          appName={appName}
          onClose={() => {
            setCreating(false)
          }}
        />
      ) : null}
      {rekeying ? (
        <InboxSecretDialog
          appName={appName}
          hook={rekeying}
          onClose={() => {
            setRekeying(null)
          }}
        />
      ) : null}
      {pathing ? (
        <InboxTargetPathDialog
          appName={appName}
          hook={pathing}
          onClose={() => {
            setPathing(null)
          }}
        />
      ) : null}
      <ConfirmDialog
        open={testing !== null}
        onOpenChange={(next) => {
          if (!next) setTesting(null)
        }}
        title={t('test.title', { name: testing?.name })}
        description={t('test.description', { app: appName })}
        confirmLabel={t('test.send')}
        pending={test.isPending}
        onConfirm={() => {
          if (!testing) return
          test.mutate(testing.id, {
            onSuccess: (r) => {
              setTesting(null)
              toast.add(
                r.delivered
                  ? {
                      title: t('test.ok', { code: r.status_code }),
                      type: 'success',
                    }
                  : {
                      title: t('test.failed'),
                      description: r.error,
                      type: 'error',
                    },
              )
            },
            onError: (err: Error) => {
              setTesting(null)
              fail(err)
            },
          })
        }}
      />
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(next) => {
          if (!next) setDeleting(null)
        }}
        title={t('deleteTitle', { name: deleting?.name })}
        description={t('deleteDescription')}
        confirmLabel={t('delete')}
        tone="destructive"
        pending={remove.isPending}
        onConfirm={() => {
          if (!deleting) return
          remove.mutate(deleting.id, {
            onSuccess: () => {
              setDeleting(null)
            },
            onError: (err: Error) => {
              setDeleting(null)
              fail(err)
            },
          })
        }}
      />
    </Card>
  )
}

export default WebhookInboxCard

// ref: 36fab9736a45
