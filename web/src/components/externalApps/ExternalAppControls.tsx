import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlayGlassIcon, SquareGlassIcon } from '@thesvg/ui-react'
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

/** Start what is stopped, stop what runs. Stopping asks first. */
export function ExternalAppControls({ app }: Readonly<{ app: ExternalApp }>) {
  const { t } = useTranslation('externalApps')
  const run = useRunExternalApp(app.name)
  const [confirming, setConfirming] = useState(false)
  if (app.status === 'missing') return null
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
        <Button
          size="sm"
          variant="outline"
          disabled={run.isPending}
          aria-label={t('stopLabel', { name: app.name })}
          onClick={() => {
            setConfirming(true)
          }}
        >
          <SquareGlassIcon size="1.4em" />
          {t('stop')}
        </Button>
      )}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('stopTitle', { name: app.name })}
        description={t('stopBody')}
        confirmLabel={t('stop')}
        pending={run.isPending}
        error={run.error?.message}
        onConfirm={() => {
          run.mutate('stop', {
            onSuccess: () => {
              setConfirming(false)
            },
          })
        }}
      />
    </div>
  )
}
