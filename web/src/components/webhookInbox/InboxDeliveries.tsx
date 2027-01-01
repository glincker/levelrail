import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import {
  useInboxDeliveries,
  useInboxDelivery,
  useReplayInboxDelivery,
} from '../../queries/webhookInbox'
import { LoadError } from '../LoadError'

interface HookRef {
  appName: string
  hookId: string
}

function Payload({
  appName,
  hookId,
  id,
  onClose,
}: HookRef & { id: string; onClose: () => void }) {
  const { t } = useTranslation('webhookInbox')
  const delivery = useInboxDelivery(appName, hookId, id)
  const d = delivery.data
  const headers = Object.entries(d?.headers ?? {})
    .map(([name, values]) => `${name}: ${values.join(', ')}`)
    .sort()
    .join('\n')

  return (
    <ModalShell
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      size="lg"
      title={t('payload.title')}
      subtitle={t('payload.subtitle')}
    >
      {delivery.isError ? (
        <LoadError
          error={delivery.error}
          onRetry={() => void delivery.refetch()}
        />
      ) : d ? (
        <div className="grid gap-3">
          {[headers, d.binary ? t('payload.binary') : (d.body ?? '')].map(
            (text, i) => (
              <pre
                key={i}
                className="max-h-80 overflow-auto rounded-md bg-muted p-3 font-mono text-xs break-all whitespace-pre-wrap"
              >
                {text}
              </pre>
            ),
          )}
        </div>
      ) : null}
    </ModalShell>
  )
}

export function InboxDeliveries({ appName, hookId }: HookRef) {
  const { t } = useTranslation('webhookInbox')
  const list = useInboxDeliveries(appName, hookId)
  const replay = useReplayInboxDelivery(appName, hookId)
  const [viewing, setViewing] = useState<string | null>(null)
  const [replaying, setReplaying] = useState<string | null>(null)
  const fail = (message: string) =>
    toast.add({
      title: t('deliveries.replayFailed'),
      description: message,
      type: 'error',
    })

  if (list.isError) {
    return <LoadError error={list.error} onRetry={() => void list.refetch()} />
  }
  return (
    <>
      {list.data?.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('deliveries.empty')}</p>
      ) : null}
      <ul className="space-y-2">
        {(list.data ?? []).map((d) => (
          <li key={d.id} className="flex flex-wrap items-center gap-2 text-sm">
            <span>{formatDateTime(new Date(d.received_at))}</span>
            <Badge variant="outline">
              {t(`status.${d.status}`, { defaultValue: d.status })}
            </Badge>
            <span className="text-xs text-muted-foreground">
              {t('deliveries.attempts', { count: d.attempts })}
            </span>
            {d.last_error ? (
              <span className="text-xs text-destructive">{d.last_error}</span>
            ) : null}
            <div className="ml-auto flex gap-2">
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  setViewing(d.id)
                }}
              >
                {t('deliveries.view')}
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  setReplaying(d.id)
                }}
              >
                {t('deliveries.replay')}
              </Button>
            </div>
          </li>
        ))}
      </ul>
      {viewing ? (
        <Payload
          appName={appName}
          hookId={hookId}
          id={viewing}
          onClose={() => {
            setViewing(null)
          }}
        />
      ) : null}
      <ConfirmDialog
        open={replaying !== null}
        onOpenChange={(next) => {
          if (!next) setReplaying(null)
        }}
        title={t('replayTitle')}
        description={t('replayDescription', { app: appName })}
        confirmLabel={t('deliveries.replay')}
        pending={replay.isPending}
        onConfirm={() => {
          if (!replaying) return
          replay.mutate(replaying, {
            onSuccess: (d) => {
              setReplaying(null)
              if (d.last_error) fail(d.last_error)
              else toast.add({ title: t('deliveries.sent'), type: 'success' })
            },
            onError: (err: Error) => {
              setReplaying(null)
              fail(err.message)
            },
          })
        }}
      />
    </>
  )
}

// ref: fbe2c0e30c48
