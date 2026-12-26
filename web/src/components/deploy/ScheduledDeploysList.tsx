import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CalendarCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import {
  useCancelScheduledDeploy,
  useCreateScheduledDeploy,
  useScheduledDeploys,
} from '../../queries/scheduledDeploys'
import { useDeployFreezeOptional } from '../../queries/deployFreeze'
import { formatDateTime } from '@/lib/formatDate'

const WHEN_WITH_ZONE: Intl.DateTimeFormatOptions = {
  year: 'numeric',
  month: 'short',
  day: 'numeric',
  hour: 'numeric',
  minute: '2-digit',
  timeZoneName: 'short',
}

const VARIANT: Record<string, 'success' | 'warning' | 'destructive' | 'muted'> =
  {
    pending: 'muted',
    running: 'muted',
    fired: 'success',
    pending_approval: 'warning',
    skipped_freeze: 'warning',
    missed: 'warning',
    canceled: 'muted',
    failed: 'destructive',
  }

// The server refuses a run_at closer than its minimum lead (one minute by default).
const RETRY_LEAD_MS =
  (Number(import.meta.env.VITE_SCHEDULE_RETRY_LEAD_SECONDS) || 120) * 1000

const RETRYABLE = new Set(['failed', 'missed', 'skipped_freeze'])

// Upcoming and recent one-shot deploys of an app, with cancel for pending ones.
export function ScheduledDeploysList({ appName }: { appName: string }) {
  const { t } = useTranslation('smartDeploy')
  const list = useScheduledDeploys(appName)
  const cancel = useCancelScheduledDeploy(appName)
  const create = useCreateScheduledDeploy(appName)
  const freeze = useDeployFreezeOptional(appName)
  const [canceling, setCanceling] = useState<string | null>(null)
  const rows = list.data ?? []
  const frozenUntil = freeze.data?.status.frozen
    ? freeze.data.status.until
    : undefined
  if (!list.isLoading && !list.isError && rows.length === 0) return null

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <CalendarCheckGlassIcon className="size-5" aria-hidden="true" />
          {t('schedule.list.title')}
        </CardTitle>
        <p className="text-sm text-muted-foreground">
          {t('schedule.list.description')}
        </p>
      </CardHeader>
      <CardContent className="space-y-2">
        {list.isError ? (
          <p className="text-sm text-destructive">
            {t('schedule.list.loadFailed')}
          </p>
        ) : null}
        {rows.map((d) => (
          <div
            key={d.id}
            className="flex flex-wrap items-center justify-between gap-2 rounded-lg border p-3"
          >
            <div className="min-w-0 space-y-0.5">
              <p className="truncate font-mono text-sm">
                {d.kind === 'promote'
                  ? d.source_app
                    ? t('schedule.list.promoteFrom', {
                        image: d.image ?? '',
                        app: d.source_app,
                      })
                    : t('schedule.list.promote', { image: d.image ?? '' })
                  : d.kind === 'image'
                    ? t('schedule.list.image', { image: d.image ?? '' })
                    : t('schedule.list.ref', { ref: d.ref ?? '' })}
              </p>
              <p className="text-xs text-muted-foreground">
                {t('schedule.list.runsAt', {
                  when: formatDateTime(d.run_at, WHEN_WITH_ZONE),
                })}
                {d.reason ? `, ${d.reason}` : ''}
              </p>
              {d.status === 'pending' &&
              frozenUntil &&
              Date.parse(d.run_at) < Date.parse(frozenUntil) ? (
                <p role="status" className="text-xs text-warning">
                  {t('schedule.list.freezeSkip', {
                    until: formatDateTime(frozenUntil, WHEN_WITH_ZONE),
                  })}
                </p>
              ) : null}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant={VARIANT[d.status] ?? 'muted'}>
                {t(`schedule.list.status.${d.status}`)}
              </Badge>
              {RETRYABLE.has(d.status) &&
              d.kind !== 'promote' &&
              // Hidden once the same target is queued again.
              !rows.some(
                (r) =>
                  r.status === 'pending' &&
                  r.image === d.image &&
                  r.ref === d.ref,
              ) ? (
                <Button
                  size="sm"
                  variant="outline"
                  disabled={create.isPending}
                  onClick={() => {
                    create.mutate(
                      {
                        run_at: new Date(
                          Date.now() + RETRY_LEAD_MS,
                        ).toISOString(),
                        ...(d.kind === 'image'
                          ? { image: d.image }
                          : { ref: d.ref }),
                      },
                      {
                        onSuccess: () => {
                          toast.add({
                            title: t('schedule.toast.retried'),
                            type: 'success',
                          })
                        },
                        onError: (e) => {
                          toast.add({
                            title: t('schedule.toast.failed'),
                            description: e.message,
                            type: 'error',
                          })
                        },
                      },
                    )
                  }}
                >
                  {t('schedule.list.retry')}
                </Button>
              ) : null}
              {d.status === 'pending' ? (
                <Button
                  size="sm"
                  variant="outline"
                  disabled={cancel.isPending}
                  onClick={() => {
                    setCanceling(d.id)
                  }}
                >
                  {t('schedule.list.cancel')}
                </Button>
              ) : null}
            </div>
          </div>
        ))}
      </CardContent>
      <ConfirmDialog
        open={canceling !== null}
        onOpenChange={(open) => {
          if (!open) setCanceling(null)
        }}
        title={t('schedule.list.confirmTitle')}
        consequences={[t('schedule.list.confirmBody')]}
        confirmLabel={t('schedule.list.confirmAction')}
        cancelLabel={t('schedule.list.confirmKeep')}
        pendingLabel={t('schedule.list.canceling')}
        pending={cancel.isPending}
        tone="destructive"
        onConfirm={() => {
          if (canceling === null) return
          cancel.mutate(canceling, {
            onSuccess: () => {
              setCanceling(null)
              toast.add({
                title: t('schedule.toast.canceled'),
                type: 'success',
              })
            },
            onError: (e) => {
              setCanceling(null)
              toast.add({
                title: t('schedule.toast.cancelFailed'),
                description: e.message,
                type: 'error',
              })
            },
          })
        }}
      />
    </Card>
  )
}
