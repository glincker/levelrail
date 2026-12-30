import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { formatDate } from '../lib/formatDate'
import {
  useDeletePushSubscription,
  usePushSubscriptions,
} from '../queries/pushSubscriptions'
import type { PushSubscription } from '../types/pushSubscription'

export function PushDevicesList({ onRemoved }: { onRemoved?: () => void }) {
  const { t } = useTranslation('integrations')
  const { data, isPending, isError } = usePushSubscriptions()
  const remove = useDeletePushSubscription()
  const [target, setTarget] = useState<PushSubscription | null>(null)

  const nameOf = (device: PushSubscription | null) =>
    device?.user_agent || t('pushDevices.unknown')

  function close() {
    setTarget(null)
    remove.reset()
  }

  return (
    <div className="space-y-1.5">
      <p className="text-sm font-medium">{t('pushDevices.title')}</p>
      {isError ? (
        <p className="text-xs text-destructive">{t('pushDevices.loadError')}</p>
      ) : isPending ? (
        <p className="text-xs text-muted-foreground">
          {t('pushDevices.loading')}
        </p>
      ) : data.length === 0 ? (
        <p className="text-xs text-muted-foreground">
          {t('pushDevices.empty')}
        </p>
      ) : (
        <ul className="divide-y rounded-md border">
          {data.map((device) => (
            <li
              key={device.id}
              className="flex items-center justify-between gap-2 px-3 py-2"
            >
              <div className="min-w-0">
                <p className="text-xs break-words">{nameOf(device)}</p>
                {/* Rows saved without a date serialize as year 1. */}
                {Date.parse(device.created_at) > 0 && (
                  <p className="text-xs text-muted-foreground">
                    {t('pushDevices.added', {
                      date: formatDate(device.created_at),
                    })}
                  </p>
                )}
              </div>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="shrink-0 max-sm:min-h-11"
                aria-label={t('pushDevices.removeLabel', {
                  device: nameOf(device),
                })}
                onClick={() => {
                  setTarget(device)
                }}
              >
                <TrashGlassIcon className="size-4" aria-hidden="true" />
                {t('pushDevices.remove')}
              </Button>
            </li>
          ))}
        </ul>
      )}
      <ConfirmDialog
        open={target !== null}
        onOpenChange={(open) => {
          if (!open) close()
        }}
        tone="destructive"
        title={t('pushDevices.confirmTitle')}
        description={t('pushDevices.confirmBody', { device: nameOf(target) })}
        confirmLabel={t('pushDevices.confirm')}
        pendingLabel={t('pushDevices.removing')}
        pending={remove.isPending}
        error={remove.error?.message ?? null}
        onConfirm={() => {
          if (!target) return
          remove.mutate(target.id, {
            onSuccess: () => {
              close()
              onRemoved?.()
            },
          })
        }}
      />
    </div>
  )
}

// ref: 942ae176a314
