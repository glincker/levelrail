import { useState } from 'react'
import { RestoreGlassIcon } from '@thesvg/ui-react'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { useNotificationDeliveries } from '../queries/notificationChannels'
import type { NotificationChannel } from '../types/notificationChannel'
import { formatDateTime } from '@/lib/formatDate'
import { formatRelativeTime } from '@/lib/relativeTime'
import { NotificationDeliveryTimeline } from './NotificationDeliveryTimeline'
import { ClipReveal } from '@/components/ui/ClipReveal'

function formatDate(iso: string): string {
  return formatDateTime(new Date(iso))
}

const TRIGGER_LABEL: Record<string, string> = {
  test: 'Test',
  'deploy-succeeded': 'Deploy succeeded',
  'deploy-failed': 'Deploy failed',
  'alert-fired': 'Alert fired',
  'alert-resolved': 'Alert resolved',
}

function triggerLabel(trigger: string): string {
  return TRIGGER_LABEL[trigger] ?? trigger
}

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
  const [open, setOpen] = useState(false)
  const { data, isLoading, isError, error } = useNotificationDeliveries(
    channel.id,
    open,
  )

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
          History
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            &ldquo;{channel.name}&rdquo; delivery history
          </DialogTitle>
          <DialogDescription>
            Recent send attempts through this channel, newest first.
          </DialogDescription>
        </ModalHeader>
        {isLoading ? (
          <ListSkeleton rows={3} />
        ) : isError ? (
          <p className="text-sm text-destructive">{error.message}</p>
        ) : data && data.length > 0 ? (
          <div className="space-y-3">
            <NotificationDeliveryTimeline deliveries={data} />
            <ul className="max-h-80 space-y-2 overflow-y-auto">
              {data.map((delivery) => (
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
                    <Badge variant="outline">
                      {triggerLabel(delivery.trigger)}
                    </Badge>
                    {delivery.success ? (
                      <Badge variant="success">Delivered</Badge>
                    ) : (
                      <Badge variant="destructive">Failed</Badge>
                    )}
                  </div>
                  {!delivery.success && delivery.error ? (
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
            No recorded deliveries yet. Use &ldquo;Test&rdquo; to send one.
          </p>
        )}
      </div>
    </ModalShell>
  )
}
