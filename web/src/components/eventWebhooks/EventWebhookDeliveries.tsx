import { lazy, Suspense, useState } from 'react'
import { EmptyState } from '@/components/ui/empty-state'
import { useTranslation } from 'react-i18next'
import { RotateCwGlassIcon, InboxGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import {
  useEventWebhookDeliveries,
  useReplayEventDelivery,
} from '../../queries/eventWebhooks'
import type { EventDeliveryState } from '../../types/eventWebhooks'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { formatDateTime } from '@/lib/formatDate'
import { LoadError } from '../LoadError'

const ALL = 'all'

const ResendFailedDialog = lazy(() =>
  import('./ResendFailedDialog').then((m) => ({
    default: m.ResendFailedDialog,
  })),
)

// The default page size of the deliveries route: a full page can hide older failures.
const FIRST_PAGE = 50

const STATE_VARIANT = {
  pending: 'warning',
  delivered: 'success',
  dead: 'destructive',
} as const satisfies Record<EventDeliveryState, string>

const STATE_KEYS = {
  pending: 'deliveries.state.pending',
  delivered: 'deliveries.state.delivered',
  dead: 'deliveries.state.dead',
} as const satisfies Record<EventDeliveryState, string>

export function EventWebhookDeliveries({ webhookId }: { webhookId: string }) {
  const { t } = useTranslation('eventWebhooks')
  const { data } = useEventWebhookDeliveries(webhookId, true)
  const [resendFor, setResendFor] = useState<string | null>(null)
  const offer =
    data && (data.length >= FIRST_PAGE || data.some((d) => d.state === 'dead'))

  // The dialog sits outside the list so a failed refresh cannot unmount a run.
  return (
    <div className="space-y-2">
      {offer ? (
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            setResendFor(webhookId)
          }}
        >
          <RotateCwGlassIcon className="size-5" aria-hidden="true" />
          {t('resend.open')}
        </Button>
      ) : null}
      <DeliveryList webhookId={webhookId} />
      {resendFor === webhookId ? (
        <Suspense fallback={null}>
          <ResendFailedDialog
            key={webhookId}
            webhookId={webhookId}
            onClose={() => {
              setResendFor(null)
            }}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

function DeliveryList({ webhookId }: { webhookId: string }) {
  const { t } = useTranslation('eventWebhooks')
  const { data, isPending, error, refetch } = useEventWebhookDeliveries(
    webhookId,
    true,
  )
  const replay = useReplayEventDelivery()
  const { t: tLinks } = useTranslation('settings')
  const [state, setState] = useState<string>(ALL)
  const [type, setType] = useState<string>(ALL)

  if (isPending) {
    return (
      <p className="text-sm text-muted-foreground">{t('deliveries.loading')}</p>
    )
  }
  if (error) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }
  if (data.length === 0) {
    return (
      <EmptyState
        compact
        icon={<InboxGlassIcon className="size-5" />}
        title={t('deliveries.empty')}
      />
    )
  }

  const states = [...new Set(data.map((d) => d.state))]
  const types = [...new Set(data.map((d) => d.event_type))].sort()
  // A choice the refreshed page no longer holds falls back to all.
  const activeState = states.find((s) => s === state) ?? ALL
  const activeType = types.includes(type) ? type : ALL
  const rows = data.filter(
    (d) =>
      (activeState === ALL || d.state === activeState) &&
      (activeType === ALL || d.event_type === activeType),
  )

  const list = (
    <ul className="divide-y divide-border rounded-md border border-border">
      {rows.map((d) => (
        <li
          key={d.id}
          className="flex flex-wrap items-center justify-between gap-2 px-3 py-2"
        >
          <div className="min-w-0 space-y-0.5">
            <p className="flex flex-wrap items-center gap-2 text-sm text-foreground">
              <span className="font-mono">{d.event_type}</span>
              <Badge variant={STATE_VARIANT[d.state]}>
                {t(STATE_KEYS[d.state])}
              </Badge>
            </p>
            <p className="break-words text-xs text-muted-foreground">
              {t('deliveries.summary', {
                attempts: d.attempts,
                status: d.response_status || t('deliveries.noStatus'),
                when: formatDateTime(new Date(d.updated_at)),
              })}
              {d.last_error ? ` · ${d.last_error}` : ''}
            </p>
          </div>
          {d.state !== 'pending' ? (
            <Button
              variant="outline"
              size="sm"
              disabled={replay.isPending}
              onClick={() => {
                replay.mutate(d.id, {
                  onSuccess: () => {
                    toast.add({
                      title: t('deliveries.replayed'),
                      type: 'success',
                    })
                  },
                  onError: (err) => {
                    toast.add({
                      title: t('deliveries.replayFailed', {
                        message: err.message,
                      }),
                      type: 'error',
                    })
                  },
                })
              }}
            >
              <RotateCwGlassIcon className="size-5" aria-hidden="true" />
              {t('deliveries.replay')}
            </Button>
          ) : null}
        </li>
      ))}
    </ul>
  )

  return (
    <div className="space-y-2">
      <div className="flex flex-wrap gap-2">
        {states.length > 1 ? (
          <Select
            value={activeState}
            onValueChange={(v) => {
              setState(String(v))
            }}
          >
            <SelectTrigger
              className="w-44"
              aria-label={tLinks('deliveryLinks.filterState')}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>
                {tLinks('deliveryLinks.allStates')}
              </SelectItem>
              {states.map((s) => (
                <SelectItem key={s} value={s}>
                  {t(STATE_KEYS[s])}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
        {types.length > 1 ? (
          <Select
            value={activeType}
            onValueChange={(v) => {
              setType(String(v))
            }}
          >
            <SelectTrigger
              className="w-56"
              aria-label={tLinks('deliveryLinks.filterType')}
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>
                {tLinks('deliveryLinks.allTypes')}
              </SelectItem>
              {types.map((name) => (
                <SelectItem key={name} value={name}>
                  {name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : null}
      </div>
      {rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {tLinks('deliveryLinks.noMatch')}
        </p>
      ) : (
        list
      )}
    </div>
  )
}
