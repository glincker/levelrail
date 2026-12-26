import { Suspense, lazy, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { RoleGate } from '@/components/ui/RoleGate'
import { ApiError } from '../lib/apiError'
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

// The server refuses a wipe on a running app, so the dialog shows its reason.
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
          setWipeOpen(false)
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
        error={error}
        onConfirm={runWipe}
      />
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
