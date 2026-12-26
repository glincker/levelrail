import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LayersGlassIcon, RotateCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useStartApp } from '../../queries/apps'
import {
  useFunctionQueue,
  useFunctionQueueAction,
  type FunctionQueueAction,
} from '../../queries/functionQueue'
import { formatDateTime } from '../../lib/formatDate'

export function FunctionQueueCard({
  name,
  hideWhenIdle = false,
}: Readonly<{ name: string; hideWhenIdle?: boolean }>) {
  const { t } = useTranslation('functionQueue')
  const { data, error } = useFunctionQueue(name)
  const action = useFunctionQueueAction(name)
  const start = useStartApp()
  // What the person saw when they opened the dialog is what gets dropped.
  const [drop, setDrop] = useState<{ up_to_id: string; waiting: number }>()

  const [retry, setRetry] = useState<number>()
  const [skip, setSkip] = useState(false)

  if (error) {
    return hideWhenIdle ? null : (
      <p className="text-sm text-destructive">
        {t('error', { message: error.message })}
      </p>
    )
  }
  if (!data) return null
  const idle = !data.hold && data.waiting === 0 && data.given_up === 0
  if (idle && hideWhenIdle) return null

  const run = (a: FunctionQueueAction) => {
    action.mutate(a, {
      onSuccess: (res) => {
        setDrop(undefined)
        setRetry(undefined)
        setSkip(false)
        toast.add({ title: t(`done.${a.verb}`, { n: res.calls }) })
        if (res.left) toast.add({ title: t('left', { n: res.left }) })
      },
      onError: (err) => {
        setDrop(undefined)
        setRetry(undefined)
        setSkip(false)
        toast.add({ title: err.message, type: 'error' })
      },
    })
  }
  // A pause after timeouts is the only hold that sending now can end.
  const canSend = !data.hold || data.hold === 'timeouts'

  return (
    <section className="space-y-3 rounded-lg border p-4">
      <h3 className="flex items-center gap-2 text-sm font-semibold">
        <LayersGlassIcon size="1.4em" aria-hidden="true" />
        {t('title')}
      </h3>
      <p className="text-sm">
        {t('counts', {
          waiting: data.waiting,
          running: data.running,
          givenUp: data.given_up_last_day,
        })}
      </p>
      {data.hold ? (
        <p className="text-sm font-medium text-destructive">
          {t(`hold.${data.hold}`, { name })}
        </p>
      ) : null}
      {data.hold && data.waiting > 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('heldNote', { max: data.held_max })}
        </p>
      ) : null}
      {data.oldest_waiting_at ? (
        <p className="text-sm text-muted-foreground">
          {t('oldest', {
            time: formatDateTime(data.oldest_waiting_at),
          })}
        </p>
      ) : null}
      {data.last_give_up_note ? (
        <p className="break-words text-xs text-muted-foreground">
          {t('lastGivenUp', { note: data.last_give_up_note })}
        </p>
      ) : null}
      <div className="flex flex-wrap gap-2">
        {data.hold === 'stopped' ? (
          <Button
            type="button"
            size="sm"
            disabled={start.isPending}
            onClick={() => {
              start.mutate(name, {
                onError: (err) => {
                  toast.add({ title: err.message, type: 'error' })
                },
              })
            }}
          >
            {t('start')}
          </Button>
        ) : null}
        {data.waiting > 0 && canSend ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={action.isPending}
            onClick={() => {
              run({ verb: 'release' })
            }}
          >
            {t('send')}
          </Button>
        ) : null}
        {data.retryable > 0 && canSend ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={action.isPending}
            onClick={() => {
              setRetry(data.retryable)
            }}
          >
            <RotateCwGlassIcon size="1.4em" />
            {t('retry', { n: data.retryable })}
          </Button>
        ) : null}
        {data.waiting > 0 ? (
          <>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={action.isPending}
              onClick={() => {
                setSkip(true)
              }}
            >
              {t('skip')}
            </Button>
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={action.isPending || !data.up_to_id}
              onClick={() => {
                setDrop({
                  up_to_id: data.up_to_id ?? '',
                  waiting: data.waiting,
                })
              }}
            >
              {t('drop')}
            </Button>
          </>
        ) : null}
      </div>
      {retry ? (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) setRetry(undefined)
          }}
          title={t('confirmRetry.title', { n: retry })}
          description={t('confirmRetry.body', { name })}
          confirmLabel={t('retry', { n: retry })}
          pending={action.isPending}
          onConfirm={() => {
            run({ verb: 'retry', count: retry })
          }}
        />
      ) : null}
      {skip && data.waiting > 0 ? (
        <ConfirmDialog
          open
          onOpenChange={setSkip}
          title={t('confirmSkip.title')}
          description={t('confirmSkip.body', { name })}
          confirmLabel={t('skip')}
          tone="destructive"
          pending={action.isPending}
          onConfirm={() => {
            run({ verb: 'skip' })
          }}
        />
      ) : null}
      {drop ? (
        <ConfirmDialog
          open
          onOpenChange={(open) => {
            if (!open) setDrop(undefined)
          }}
          title={t('confirm.title', { n: drop.waiting })}
          description={t('confirm.body', { name })}
          confirmLabel={t('drop')}
          tone="destructive"
          pending={action.isPending}
          onConfirm={() => {
            run({ verb: 'drop', ...drop })
          }}
        />
      ) : null}
    </section>
  )
}

// ref: e2d7efad6831
