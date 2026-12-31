import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import {
  useDeadLetters,
  useDiscardInvocation,
  useRetryInvocation,
} from '../../queries/functionTriggers'

export function DeadLetters() {
  const { t } = useTranslation('functions')
  const { data, error } = useDeadLetters()
  const retry = useRetryInvocation()
  const discard = useDiscardInvocation()
  const { t: tr } = useTranslation('deadLetterRetry')
  const [sending, setSending] = useState(false)
  const [discarding, setDiscarding] = useState(false)
  const [confirmIds, setConfirmIds] = useState<string[] | null>(null)
  const busy = sending || discarding

  if (error) {
    return (
      <p className="text-sm text-destructive">
        {t('triggers.dead.error', { message: error.message })}
      </p>
    )
  }

  const onError = (err: Error) => {
    toast.add({ title: err.message, type: 'error' })
  }

  async function retryAll(ids: string[]) {
    setSending(true)
    let failed = 0
    for (const id of ids) {
      try {
        await retry.mutateAsync(id)
      } catch {
        failed += 1
      }
    }
    setSending(false)
    toast.add({
      title: tr('result', { sent: ids.length - failed, failed }),
      type: failed > 0 ? 'error' : 'success',
    })
  }

  async function discardAll(ids: string[]) {
    setDiscarding(true)
    let failed = 0
    for (const id of ids) {
      try {
        await discard.mutateAsync(id)
      } catch {
        failed += 1
      }
    }
    setDiscarding(false)
    setConfirmIds(null)
    toast.add({
      title: tr('discardResult', { discarded: ids.length - failed, failed }),
      type: failed > 0 ? 'error' : 'success',
    })
  }

  return (
    <section className="space-y-3" aria-labelledby="dead-letters-title">
      <div>
        <h2 id="dead-letters-title" className="text-base font-semibold">
          {t('triggers.dead.title')}
        </h2>
        <p className="text-sm text-muted-foreground">
          {t('triggers.dead.description')}
        </p>
      </div>
      {data && data.length > 1 ? (
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={busy || retry.isPending}
            onClick={() => {
              void retryAll(data.map((inv) => inv.id))
            }}
          >
            <RotateCwGlassIcon size="1.4em" />
            {tr('all', { count: data.length })}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={busy || discard.isPending}
            onClick={() => {
              setConfirmIds(data.map((inv) => inv.id))
            }}
          >
            <TrashGlassIcon size="1.4em" />
            {tr('discardAll', { count: data.length })}
          </Button>
        </div>
      ) : null}
      {confirmIds ? (
        <ConfirmDialog
          open
          onOpenChange={(o) => {
            if (!o && !discarding) setConfirmIds(null)
          }}
          tone="destructive"
          title={tr('discardTitle', { count: confirmIds.length })}
          consequences={[tr('discardConsequence')]}
          confirmLabel={tr('discardConfirm')}
          pendingLabel={tr('discardPending')}
          pending={discarding}
          onConfirm={() => {
            void discardAll(confirmIds)
          }}
        />
      ) : null}
      {!data || data.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('triggers.dead.empty')}
        </p>
      ) : (
        <ul className="divide-y rounded-lg border">
          {data.map((inv) => (
            <li
              key={inv.id}
              className="flex flex-wrap items-center gap-3 p-3 text-sm"
            >
              <div className="min-w-0 flex-1">
                <p className="font-medium">
                  {inv.function}{' '}
                  <span className="font-mono text-xs text-muted-foreground">
                    {inv.method} {inv.path}
                  </span>
                </p>
                <p className="truncate text-xs text-muted-foreground">
                  {t('triggers.dead.detail', {
                    attempts: inv.attempts,
                    max: inv.max_attempts,
                    code: inv.last_status_code ?? 0,
                    error: inv.last_error ?? '',
                  })}
                </p>
              </div>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busy || retry.isPending}
                onClick={() => {
                  retry.mutate(inv.id, { onError })
                }}
              >
                <RotateCwGlassIcon size="1.4em" />
                {t('triggers.dead.retry')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={busy || discard.isPending}
                onClick={() => {
                  discard.mutate(inv.id, { onError })
                }}
              >
                <TrashGlassIcon size="1.4em" />
                {t('triggers.dead.discard')}
              </Button>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
