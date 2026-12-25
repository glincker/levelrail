import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { formatDateTime } from '@/lib/formatDate'
import {
  useCatchUp,
  useWebhookBacklog,
  type BacklogItem,
  type CatchUpAction,
} from '../../queries/webhookCatchup'

// Opens by itself once after a resume; nothing is sent until a button is pressed.
export default function StatusCatchUp({
  hookId,
  autoOpen,
}: Readonly<{ hookId: string; autoOpen: boolean }>) {
  const { t } = useTranslation('webhookCatchup')
  const backlog = useWebhookBacklog(hookId)
  const catchUp = useCatchUp(hookId)
  const [open, setOpen] = useState<boolean | null>(null)

  const missed = backlog.data?.missed ?? []
  const failed = backlog.data?.failed ?? []
  const total = missed.length + failed.length
  if (total === 0 && !catchUp.data) return null

  const isOpen = open ?? (autoOpen && missed.length > 0)
  const items = missed.length > 0 ? missed : failed
  const run = (action: CatchUpAction) => {
    catchUp.mutate({ action, ids: items.map((i) => i.id) })
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      {total > 0 ? (
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            catchUp.reset()
            setOpen(true)
          }}
        >
          {t('open', { count: total })}
        </Button>
      ) : null}
      {catchUp.data ? (
        <p role="status" className="text-xs text-muted-foreground">
          {t('done', {
            queued: catchUp.data.queued,
            skipped: catchUp.data.skipped,
            unpublished: catchUp.data.unpublished,
          })}
        </p>
      ) : null}
      <ModalShell
        open={isOpen && total > 0}
        onOpenChange={setOpen}
        title={
          missed.length > 0
            ? t('missedTitle', { count: missed.length })
            : t('failedTitle', { count: failed.length })
        }
        footer={
          <div className="flex flex-wrap justify-end gap-2">
            <Button
              type="button"
              variant="ghost"
              disabled={catchUp.isPending}
              onClick={() => run('skip')}
            >
              {t('skip')}
            </Button>
            <Button
              type="button"
              variant="outline"
              disabled={catchUp.isPending}
              onClick={() => run('latest')}
            >
              {t('latest')}
            </Button>
            <Button
              type="button"
              disabled={catchUp.isPending}
              onClick={() => run('send')}
            >
              {t('send')}
            </Button>
          </div>
        }
      >
        <div className="space-y-2 text-sm">
          <p className="text-muted-foreground">{t('order')}</p>
          {backlog.data?.capped ? <p>{t('capped')}</p> : null}
          <ItemList items={items} />
          <p className="text-xs text-muted-foreground">{t('earlier')}</p>
          {catchUp.isError ? (
            <p role="alert" className="text-destructive">
              {catchUp.error.message}
            </p>
          ) : null}
        </div>
      </ModalShell>
    </div>
  )
}

function ItemList({ items }: Readonly<{ items: BacklogItem[] }>) {
  return (
    <ul className="max-h-64 space-y-1 overflow-y-auto text-xs">
      {items.map((i) => (
        <li key={i.id} className="flex flex-wrap gap-x-2">
          <span>{formatDateTime(new Date(i.created_at))}</span>
          <code className="font-mono">{i.event_type}</code>
          <span className="break-all">{i.subject}</span>
        </li>
      ))}
    </ul>
  )
}

// ref: 07b83534d7dd
