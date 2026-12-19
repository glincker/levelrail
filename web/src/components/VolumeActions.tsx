import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { ApiError } from '../lib/apiError'
import {
  useGrowVolume,
  useWipeVolume,
  volumeWipeStepUp,
} from '../queries/volumeActions'
import { StepUpDialog } from './env/StepUpDialog'

// The server refuses a wipe on a running app and when the driver cannot grow, so the
// dialogs show its reason instead of hiding the buttons.
export function VolumeActions({
  app,
  volume,
}: {
  app: string
  volume: string
}) {
  const { t } = useTranslation('appFiles')
  const grow = useGrowVolume(app, volume)
  const wipe = useWipeVolume(app, volume)
  const [growOpen, setGrowOpen] = useState(false)
  const [wipeOpen, setWipeOpen] = useState(false)
  const [stepUp, setStepUp] = useState(false)
  const [size, setSize] = useState('')
  const [error, setError] = useState<string | null>(null)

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
      <div className="flex gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => {
            setError(null)
            setGrowOpen(true)
          }}
        >
          {t('volumes.actions.grow')}
        </Button>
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
      <ConfirmDialog
        open={growOpen}
        onOpenChange={setGrowOpen}
        title={t('volumes.actions.growTitle', { name: volume })}
        description={t('volumes.actions.growDescription')}
        confirmLabel={t('volumes.actions.grow')}
        pending={grow.isPending}
        confirmDisabled={size.trim() === ''}
        error={error}
        onConfirm={() => {
          setError(null)
          grow.mutate(
            { size: size.trim() },
            {
              onSuccess: () => {
                setGrowOpen(false)
              },
              onError: (err) => {
                setError(err.message)
              },
            },
          )
        }}
      >
        <Input
          value={size}
          placeholder="20G"
          aria-label={t('volumes.actions.sizeLabel')}
          className="font-mono"
          onChange={(e) => {
            setSize(e.target.value)
          }}
        />
      </ConfirmDialog>
      <ConfirmDialog
        open={wipeOpen}
        onOpenChange={setWipeOpen}
        tone="destructive"
        solidConfirm
        focusCancel
        title={t('volumes.actions.wipeTitle', { name: volume })}
        description={t('volumes.actions.wipeDescription')}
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
