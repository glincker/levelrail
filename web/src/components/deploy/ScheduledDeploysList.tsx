import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CalendarCheckGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import {
  useCancelScheduledDeploy,
  useCreateScheduledDeploy,
  useScheduledDeploys,
  useUpdateScheduledDeploy,
  type ScheduledDeploy,
  type ScheduledDeployChanges,
} from '../../queries/scheduledDeploys'
import { toLocalInput } from '@/lib/deployFreeze'
import { validateScheduleAt } from '@/lib/scheduleAt'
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

// Sends only what changed, so an untouched field keeps its server value.
function EditScheduledDeployDialog({
  appName,
  deploy,
  onClose,
}: {
  appName: string
  deploy: ScheduledDeploy
  onClose: () => void
}) {
  const { t } = useTranslation('smartDeploy')
  const update = useUpdateScheduledDeploy(appName)
  const field = deploy.kind === 'git' ? 'ref' : 'image'
  const [initialWhen] = useState(() => toLocalInput(deploy.run_at))
  const [when, setWhen] = useState(initialWhen)
  const [target, setTarget] = useState(deploy[field] ?? '')
  const [timeError, setTimeError] = useState<string | null>(null)

  const changes: ScheduledDeployChanges = {}
  if (target.trim() !== (deploy[field] ?? '')) changes[field] = target.trim()
  const dirty = when !== initialWhen || changes[field] !== undefined
  // Someone else scheduled it: saving again confirms the target shown here.
  const mustConfirm = update.error?.code === 'schedule_target_required'

  return (
    <ModalShell
      open
      size="sm"
      title={t('schedule.edit.title')}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (!dirty || !target.trim()) return
          const next: ScheduledDeployChanges = { ...changes }
          if (when !== initialWhen) {
            const at = validateScheduleAt(when, Date.now())
            setTimeError(at.error)
            if (at.error) return
            next.run_at = at.iso
          }
          if (mustConfirm) next[field] = target.trim()
          next.updated_at = deploy.updated_at
          update.mutate(
            { id: deploy.id, changes: next },
            {
              onSuccess: () => {
                toast.add({
                  title: t('schedule.toast.updated'),
                  type: 'success',
                })
                onClose()
              },
            },
          )
        }}
      >
        <label className="block space-y-1 text-sm">
          <span>{t('schedule.whenLabel')}</span>
          <Input
            type="datetime-local"
            value={when}
            onChange={(e) => {
              setWhen(e.target.value)
              setTimeError(null)
            }}
          />
        </label>
        <label className="block space-y-1 text-sm">
          <span>{t(`schedule.edit.${field}`)}</span>
          <Input
            value={target}
            onChange={(e) => {
              setTarget(e.target.value)
            }}
          />
        </label>
        <p className="text-xs text-muted-foreground">
          {t('schedule.edit.note')}
        </p>
        {timeError ? (
          <p role="alert" className="text-sm text-destructive">
            {t(`schedule.${timeError}`)}
          </p>
        ) : null}
        {update.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {mustConfirm
              ? t('schedule.edit.confirmTarget')
              : update.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('schedule.edit.close')}
          </Button>
          <Button
            type="submit"
            disabled={!dirty || !target.trim() || update.isPending}
          >
            {t(
              update.isPending ? 'schedule.edit.saving' : 'schedule.edit.save',
            )}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// Upcoming and recent one-shot deploys of an app, with cancel for pending ones.
export function ScheduledDeploysList({ appName }: { appName: string }) {
  const { t } = useTranslation('smartDeploy')
  const list = useScheduledDeploys(appName)
  const cancel = useCancelScheduledDeploy(appName)
  const create = useCreateScheduledDeploy(appName)
  const freeze = useDeployFreezeOptional(appName)
  const [canceling, setCanceling] = useState<string | null>(null)
  const [editing, setEditing] = useState<ScheduledDeploy | null>(null)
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
              {d.status === 'pending' && d.kind !== 'promote' ? (
                <Button
                  size="sm"
                  variant="outline"
                  onClick={() => {
                    setEditing(d)
                  }}
                >
                  {t('schedule.list.edit')}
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
      {editing ? (
        <EditScheduledDeployDialog
          appName={appName}
          deploy={editing}
          onClose={() => {
            setEditing(null)
          }}
        />
      ) : null}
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
