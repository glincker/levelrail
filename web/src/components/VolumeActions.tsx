import { LoadError } from '@/components/LoadError'
import { Suspense, lazy, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { RoleGate } from '@/components/ui/RoleGate'
import { ApiError } from '../lib/apiError'
import { appDetailQueryOptions, useStartApp, useStopApp } from '../queries/apps'
import {
  useWipeVolume,
  volumeExportURL,
  volumeWipeStepUp,
} from '../queries/volumeActions'
import { StepUpDialog } from './env/StepUpDialog'

const VolumeImportDialog = lazy(() =>
  import('./VolumeImportDialog').then((m) => ({
    default: m.VolumeImportDialog,
  })),
)

// The server refuses a wipe on a running app, so the dialog offers to stop it.
export function VolumeActions({
  app,
  volume,
}: {
  app: string
  volume: string
}) {
  const { t } = useTranslation('appFiles')
  const wipe = useWipeVolume(app, volume)
  const [wipeOpen, setWipeOpen] = useState(false)
  const [stepUp, setStepUp] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [importOpen, setImportOpen] = useState(false)
  const [stoppedHere, setStoppedHere] = useState(false)
  const [wiped, setWiped] = useState(false)
  const detail = useQuery({
    ...appDetailQueryOptions(app),
    enabled: wipeOpen,
  })
  const stop = useStopApp()
  const start = useStartApp()
  const running = detail.data?.suspended === false
  // Kept open after the wipe only when this dialog is what stopped the app.
  const offerStart = wiped && stoppedHere

  const closeWipe = () => {
    setWipeOpen(false)
  }

  const runWipe = () => {
    setError(null)
    wipe.mutate(
      { confirm_name: volume },
      {
        onSuccess: () => {
          toast.add({
            title: t('volumes.actions.wiped', { name: volume }),
            type: 'success',
          })
          if (stoppedHere) setWiped(true)
          else closeWipe()
        },
        onError: (err) => {
          if (err instanceof ApiError && err.code === 'step_up_required') {
            setStepUp(true)
            return
          }
          setError(err.message)
        },
      },
    )
  }

  return (
    <>
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <RoleGate ability="write:sensitive">
          <Button
            variant="outline"
            size="sm"
            nativeButton={false}
            render={<a href={volumeExportURL(app, volume)} download />}
          >
            {t('volumes.actions.download')}
          </Button>
        </RoleGate>
        <RoleGate ability="write:sensitive">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              setImportOpen(true)
            }}
          >
            {t('volumes.actions.upload')}
          </Button>
        </RoleGate>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            setError(null)
            setWiped(false)
            setStoppedHere(false)
            stop.reset()
            start.reset()
            setWipeOpen(true)
          }}
        >
          {t('volumes.actions.wipe')}
        </Button>
      </div>
      {importOpen ? (
        <Suspense fallback={null}>
          <VolumeImportDialog
            app={app}
            volume={volume}
            onClose={() => {
              setImportOpen(false)
            }}
          />
        </Suspense>
      ) : null}
      <ConfirmDialog
        open={wipeOpen}
        onOpenChange={setWipeOpen}
        tone="destructive"
        solidConfirm
        focusCancel
        title={t('volumes.actions.wipeTitle', { name: volume })}
        description={`${t('volumes.actions.wipeDescription')} ${t('volumes.actions.wipeOtherNodes')}`}
        confirmLabel={t('volumes.actions.wipe')}
        pendingLabel={t('volumes.actions.wiping')}
        pending={wipe.isPending}
        requireTyped={volume}
        confirmDisabled={running || stop.isPending || wiped}
        cancelLabel={wiped ? t('volumes.import.close') : undefined}
        error={error ?? stop.error?.message ?? start.error?.message}
        onConfirm={runWipe}
      >
        {detail.isError && !detail.data ? (
          <LoadError
            error={detail.error}
            onRetry={() => void detail.refetch()}
          />
        ) : null}
        {running && !offerStart ? (
          <Alert variant="warning">
            <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
              {t('volumes.actions.stopFirst', { app })}
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={stop.isPending}
                onClick={() => {
                  setError(null)
                  stop.mutate(app, {
                    onSuccess: () => {
                      setStoppedHere(true)
                    },
                  })
                }}
              >
                {stop.isPending
                  ? t('volumes.import.stopping')
                  : t('volumes.import.stop')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}
        {offerStart ? (
          <Alert variant="success">
            <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
              {t('volumes.actions.wiped', { name: volume })}
              {running ? null : (
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  disabled={start.isPending}
                  onClick={() => {
                    start.mutate(app, { onSuccess: closeWipe })
                  }}
                >
                  {t('volumes.import.start')}
                </Button>
              )}
            </AlertDescription>
          </Alert>
        ) : null}
      </ConfirmDialog>
      <StepUpDialog
        scope={stepUp ? volumeWipeStepUp(app) : null}
        description={t('volumes.actions.stepUp')}
        onVerified={() => {
          setStepUp(false)
          runWipe()
        }}
        onCancel={() => {
          setStepUp(false)
        }}
      />
    </>
  )
}

// ref: b9921406171c
