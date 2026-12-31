import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  PauseGlassIcon,
  RestoreGlassIcon,
  SendGlassIcon,
} from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import {
  useNotificationDeliveries,
  useRetryNotificationDelivery,
  useTestExistingNotificationChannel,
} from '../queries/notificationChannels'
import {
  deliveryOutcome,
  heldReason,
  unrecoveredFailures,
  type NotificationChannel,
} from '../types/notificationChannel'
import { formatDateTime } from '@/lib/formatDate'
import { formatRelativeTime } from '@/lib/relativeTime'
import { NotificationDeliveryTimeline } from './NotificationDeliveryTimeline'
import { ClipReveal } from '@/components/ui/ClipReveal'

function formatDate(iso: string): string {
  return formatDateTime(new Date(iso))
}

const TRIGGERS = [
  'test',
  'deploy-succeeded',
  'deploy-failed',
  'alert-fired',
  'alert-resolved',
] as const

const MAX_ERROR_LENGTH = 140

function truncateError(error: string): string {
  if (error.length <= MAX_ERROR_LENGTH) {
    return error
  }
  return error.slice(0, MAX_ERROR_LENGTH) + '...'
}

// Per-channel send history: deploy outcomes, alert rules, and test-send
// clicks alike, all funneled into the same delivery record on the
// backend (internal/alerting's recordDelivery), so this is the one place
// an operator answers "did this channel actually work last time."
export function NotificationDeliveryHistoryDialog({
  channel,
}: {
  channel: NotificationChannel
}) {
  const { t } = useTranslation(['settings', 'alertSetup'])
  const { t: tc } = useTranslation('common')
  const retry = useRetryNotificationDelivery()
  const [open, setOpen] = useState(false)
  const [failedOnly, setFailedOnly] = useState(false)
  const test = useTestExistingNotificationChannel()
  const { data, isLoading, isFetching, isError, error } =
    useNotificationDeliveries(channel.id, open)
  const [retryingAll, setRetryingAll] = useState(false)
  const failed = data?.filter((d) => deliveryOutcome(d) === 'failed') ?? []
  const failedCount = failed.length
  const pending = unrecoveredFailures(data ?? [])
  const rows = failedOnly
    ? data?.filter((d) => deliveryOutcome(d) === 'failed')
    : data

  const triggerLabel = (trigger: string): string => {
    const known = TRIGGERS.find((id) => id === trigger)
    return known ? t(`deliveryHistory.trigger.${known}`) : trigger
  }

  const sendTest = () => {
    test.mutate(channel.id, {
      onSuccess: () =>
        toast.add({ title: t('deliveryHistory.testOk'), type: 'success' }),
      onError: (err) =>
        toast.add({
          title: t('deliveryHistory.testFailed'),
          description: err.message,
          type: 'error',
        }),
    })
  }

  const retryDelivery = (deliveryId: string) => {
    retry.mutate(
      { id: channel.id, deliveryId },
      {
        onSuccess: () =>
          toast.add({
            title: t('deliveryHistory.delivered'),
            type: 'success',
          }),
        onError: (err) =>
          toast.add({
            title: t('deliveryHistory.failed'),
            description: err.message,
            type: 'error',
          }),
      },
    )
  }

  const retryAll = async () => {
    setRetryingAll(true)
    let sent = 0
    let failedAgain = 0
    for (const { id: deliveryId } of pending) {
      try {
        await retry.mutateAsync({ id: channel.id, deliveryId })
        sent++
      } catch {
        failedAgain++
      }
    }
    setRetryingAll(false)
    toast.add({
      title: t('deliveryHistory.retryAllDone', { sent, failed: failedAgain }),
      type: failedAgain > 0 ? 'error' : 'success',
    })
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={setOpen}
      size="md"
      trigger={
        <DialogTrigger
          render={<Button type="button" variant="outline" size="sm" />}
        >
          <RestoreGlassIcon className="size-5" aria-hidden="true" />
          {t('deliveryHistory.button')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t('deliveryHistory.title', { name: channel.name })}
          </DialogTitle>
          <DialogDescription>
            {t('deliveryHistory.description')}
          </DialogDescription>
        </ModalHeader>
        {isLoading ? (
          <ListSkeleton rows={3} />
        ) : isError ? (
          <p role="alert" className="text-sm text-destructive">
            {error.message}
          </p>
        ) : data && data.length > 0 ? (
          <div className="space-y-3">
            <NotificationDeliveryTimeline deliveries={data} />
            <div className="flex flex-wrap items-center gap-2">
              {failedCount > 0 ? (
                <Button
                  type="button"
                  size="sm"
                  variant={failedOnly ? 'default' : 'outline'}
                  aria-pressed={failedOnly}
                  onClick={() => {
                    setFailedOnly((v) => !v)
                  }}
                >
                  {t('deliveryHistory.failedOnly', { n: failedCount })}
                </Button>
              ) : null}
              {pending.length > 0 ? (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={retry.isPending || retryingAll || isFetching}
                  onClick={() => void retryAll()}
                >
                  {t('deliveryHistory.retryAll', { n: pending.length })}
                </Button>
              ) : null}
            </div>
            <ul className="max-h-80 space-y-2 overflow-y-auto">
              {rows?.map((delivery) => (
                <li
                  key={delivery.id}
                  className="rounded-md border border-border p-2.5 text-sm"
                >
                  <div className="flex flex-wrap items-center gap-2">
                    <span
                      className="text-muted-foreground"
                      title={formatDate(delivery.created_at)}
                    >
                      {formatRelativeTime(delivery.created_at)}
                    </span>
                    {deliveryOutcome(delivery) === 'held' ? (
                      <Badge variant="outline">
                        <PauseGlassIcon className="size-4" aria-hidden="true" />
                        {t('alertSetup:held.label')}
                      </Badge>
                    ) : (
                      <>
                        <Badge variant="outline">
                          {triggerLabel(delivery.trigger)}
                        </Badge>
                        {delivery.success ? (
                          <Badge variant="success">
                            {t('deliveryHistory.delivered')}
                          </Badge>
                        ) : (
                          <Badge variant="destructive">
                            {t('deliveryHistory.failed')}
                          </Badge>
                        )}
                      </>
                    )}
                    {deliveryOutcome(delivery) === 'failed' ? (
                      <Button
                        type="button"
                        size="sm"
                        variant="outline"
                        className="ml-auto"
                        disabled={retry.isPending || retryingAll}
                        onClick={() => {
                          retryDelivery(delivery.id)
                        }}
                      >
                        {tc('actions.retry')}
                      </Button>
                    ) : null}
                  </div>
                  {deliveryOutcome(delivery) === 'held' ? (
                    <p className="mt-1.5 text-xs text-muted-foreground">
                      {t(
                        `alertSetup:held.reason.${heldReason(delivery.error)}`,
                      )}
                    </p>
                  ) : !delivery.success && delivery.error ? (
                    <p className="mt-1.5 truncate text-xs text-destructive">
                      <ClipReveal text={delivery.error} />
                      {truncateError(delivery.error)}
                    </p>
                  ) : null}
                </li>
              ))}
            </ul>
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('deliveryHistory.empty')}
          </p>
        )}
      </div>
      <ModalFooter>
        <Button type="button" disabled={test.isPending} onClick={sendTest}>
          <SendGlassIcon className="size-5" aria-hidden="true" />
          {test.isPending
            ? t('deliveryHistory.sending')
            : t('deliveryHistory.sendTest')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}
