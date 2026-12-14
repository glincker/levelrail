import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Badge } from '@/components/ui/badge'
import { formatDateTime } from '@/lib/formatDate'
import {
  useDeleteOnCallOverride,
  type OnCallOverride,
} from '../../queries/oncall'

export function OverrideRow({
  scheduleId,
  override,
  name,
  canWrite,
}: Readonly<{
  scheduleId: string
  override: OnCallOverride
  name: string
  canWrite: boolean
}>) {
  const { t } = useTranslation('oncall')
  const del = useDeleteOnCallOverride(scheduleId)
  const [err, setErr] = useState<string | null>(null)
  return (
    <li className="flex flex-wrap items-center gap-2 text-sm">
      <Badge variant="outline">{t('override')}</Badge>
      <span className="font-medium">{name}</span>
      <span className="text-muted-foreground tabular-nums">
        {formatDateTime(override.starts_at, {
          dateStyle: 'medium',
          timeStyle: 'short',
        })}
        {' - '}
        {formatDateTime(override.ends_at, {
          dateStyle: 'medium',
          timeStyle: 'short',
        })}
      </span>
      {canWrite ? (
        <ConfirmAction
          title={t('removeOverrideTitle', { name })}
          consequences={[t('removeOverrideConsequence')]}
          confirmLabel={t('remove')}
          pendingLabel={t('removing')}
          pending={del.isPending}
          error={err}
          onOpenChange={() => {
            del.reset()
            setErr(null)
          }}
          onConfirm={(close) => {
            del.mutate(override.id, {
              onSuccess: close,
              onError: (e) => setErr(e.message),
            })
          }}
          trigger={(open) => (
            <Button
              type="button"
              size="sm"
              variant="ghost"
              className="ml-auto"
              onClick={open}
            >
              {t('remove')}
            </Button>
          )}
        />
      ) : null}
    </li>
  )
}

// ref: d5bc703319e8
