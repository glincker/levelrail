import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  PlayGlassIcon,
  RefreshCwGlassIcon,
  SquareGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  useRunExternalApp,
  type ExternalApp,
  type ExternalAppStatus,
} from '../../queries/externalApps'

const VARIANT = {
  running: 'success',
  partial: 'warning',
  paused: 'warning',
  stopped: 'muted',
  missing: 'warning',
} as const

export function ExternalStatus({
  status,
}: Readonly<{ status: ExternalAppStatus }>) {
  const { t } = useTranslation('externalApps')
  return <Badge variant={VARIANT[status]}>{t(`status.${status}`)}</Badge>
}

/** Start what is stopped; stop or restart what runs. Both of those ask first. */
export function ExternalAppControls({
  app,
  onPage = false,
}: Readonly<{
  app: ExternalApp
  /** Shown on the app's own page, where there is nowhere else to review. */
  onPage?: boolean
}>) {
  const { t } = useTranslation('externalApps')
  const { t: tc } = useTranslation('externalControls')
  const run = useRunExternalApp(app.name)
  const [confirming, setConfirming] = useState<'stop' | 'restart' | null>(null)
  // Kept after closing, so the dialog does not change wording as it fades.
  const [asked, setAsked] = useState<'stop' | 'restart'>('stop')
  const ask = (action: 'stop' | 'restart') => {
    run.reset()
    setAsked(action)
    setConfirming(action)
  }
  if (app.status === 'missing')
    return onPage ? null : (
      <Button
        size="sm"
        variant="outline"
        aria-label={tc('reviewLabel', { name: app.name })}
        render={<Link to="/external-apps/$name" params={{ name: app.name }} />}
        nativeButton={false}
      >
        {tc('review')}
      </Button>
    )
  return (
    <div className="flex items-center gap-2">
      {app.status === 'stopped' || app.status === 'partial' ? (
        <Button
          size="sm"
          variant="outline"
          disabled={run.isPending}
          aria-label={t('startLabel', { name: app.name })}
          onClick={() => {
            run.mutate('start')
          }}
        >
          <PlayGlassIcon size="1.4em" />
          {t('start')}
        </Button>
      ) : null}
      {app.status === 'stopped' ? null : (
        <>
          <Button
            size="sm"
            variant="outline"
            disabled={run.isPending}
            aria-label={t('restartLabel', { name: app.name })}
            onClick={() => {
              ask('restart')
            }}
          >
            <RefreshCwGlassIcon size="1.4em" />
            {t('restart')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={run.isPending}
            aria-label={t('stopLabel', { name: app.name })}
            onClick={() => {
              ask('stop')
            }}
          >
            <SquareGlassIcon size="1.4em" />
            {t('stop')}
          </Button>
        </>
      )}
      <ConfirmDialog
        open={confirming !== null}
        onOpenChange={(open) => {
          if (!open) setConfirming(null)
        }}
        title={t(`${asked}Title`, { name: app.name })}
        description={t(`${asked}Body`)}
        confirmLabel={t(asked)}
        pending={run.isPending}
        error={run.error?.message}
        onConfirm={() => {
          run.mutate(asked, {
            onSuccess: () => {
              setConfirming(null)
            },
          })
        }}
      />
    </div>
  )
}
