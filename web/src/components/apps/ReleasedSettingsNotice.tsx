import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlayGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { formatDateTime } from '../../lib/formatDate'
import type { ReleasedStatus } from '../../queries/appTimeline'
import { useStartOnRelease } from '../../queries/releasedStart'

/** What an app runs with while its saved changes wait for an approved deploy, and how to start it. */
export default function ReleasedSettingsNotice({
  appName,
  released,
}: Readonly<{ appName: string; released: ReleasedStatus }>) {
  const { t } = useTranslation('deploys')
  const start = useStartOnRelease(appName)
  // The dialog keeps the list and plan it opened with, so a poll never swaps what is being confirmed.
  const [confirming, setConfirming] = useState<ReleasedStatus | null>(null)
  const at = formatDateTime(released.released_at)
  const describe = (status: ReleasedStatus) =>
    status.changes.map((change) => {
      const kind = t(`pendingChanges.kind.${change.kind}`)
      return change.keys?.length ? `${kind}: ${change.keys.join(', ')}` : kind
    })
  const plan = released.plan ?? ''

  let text = t(
    released.stopped
      ? 'pendingChanges.releasedStopped'
      : 'pendingChanges.releasedRunning',
    { at, count: released.waiting },
  )
  if (!released.readable) text = t('pendingChanges.releasedUnreadable')

  return (
    <Alert role="status" className="flex flex-wrap items-center gap-2 py-1.5">
      <TriangleAlertGlassIcon
        className="size-6 shrink-0 text-tone-warning"
        aria-hidden="true"
      />
      <AlertDescription className="min-w-0 flex-1 space-y-0.5">
        <p className="font-medium text-foreground">{text}</p>
        <p className="break-words text-muted-foreground">
          {describe(released).join('; ')}
        </p>
        {released.changes.some((change) => change.kind === 'secret') ? (
          <p className="text-muted-foreground">
            {t('pendingChanges.releasedSecrets')}
          </p>
        ) : null}
        {start.isError && confirming === null ? (
          <p role="alert" className="text-destructive">
            {start.error.message}
          </p>
        ) : null}
      </AlertDescription>
      {released.stopped ? (
        <div className="flex flex-wrap gap-2">
          {released.can_release && plan !== '' ? (
            <Button
              size="sm"
              variant="outline"
              disabled={start.isPending}
              onClick={() => {
                start.reset()
                setConfirming(released)
              }}
            >
              {t('pendingChanges.releaseAndStart')}
            </Button>
          ) : null}
          {released.readable ? (
            <Button
              size="sm"
              disabled={start.isPending}
              onClick={() => {
                start.mutate('')
              }}
            >
              <PlayGlassIcon className="size-5" aria-hidden="true" />
              {t('pendingChanges.startReleased')}
            </Button>
          ) : null}
        </div>
      ) : null}
      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(open) => {
          if (!open) setConfirming(null)
        }}
        title={t('pendingChanges.releaseTitle', { name: appName })}
        description={t('pendingChanges.releaseDescription')}
        consequences={confirming ? describe(confirming) : []}
        confirmLabel={t('pendingChanges.releaseAndStart')}
        pending={start.isPending}
        error={start.isError ? start.error.message : null}
        focusCancel
        onConfirm={() => {
          if (!confirming?.plan) return
          start.mutate(confirming.plan, {
            onSuccess: () => {
              setConfirming(null)
            },
          })
        }}
      />
    </Alert>
  )
}

// ref: 8bbc0e5f862e
