import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon, RotateCwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useRestartModel, useRotateModelApiKey } from '../queries/models'
import type { ModelResource } from '../types/models'
import { ModelKeyRevealDialog } from './ModelKeyRevealDialog'

// Restart and key rotation, shared by the list row and the detail header.
export function ModelActions({ model }: { model: ModelResource }) {
  const { t } = useTranslation('models')
  const restart = useRestartModel()
  const rotate = useRotateModelApiKey()
  const [confirming, setConfirming] = useState(false)
  const [newKey, setNewKey] = useState<string | null>(null)
  const deleting = model.status.reason === 'Deleting'
  const name = model.name

  return (
    <>
      {/* An external endpoint has no engine to restart. */}
      {model.external ? null : (
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={t('actions.restartOf', { name })}
          title={t('actions.restart')}
          disabled={deleting || restart.isPending}
          onClick={() => {
            restart.mutate(name, {
              onSuccess: () => {
                toast.add({
                  title: t('actions.restarting', { name }),
                  type: 'success',
                })
              },
              onError: (error) => {
                toast.add({
                  title: t('actions.restartFailed'),
                  description: error.message,
                  type: 'error',
                })
              },
            })
          }}
        >
          <RotateCwGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
      )}
      <Button
        variant="ghost"
        size="icon-sm"
        aria-label={t('actions.rotateOf', { name })}
        title={t('actions.rotate')}
        disabled={deleting || rotate.isPending}
        onClick={() => {
          rotate.reset()
          setConfirming(true)
        }}
      >
        <KeyGlassIcon size="1.4em" aria-hidden="true" />
      </Button>
      {confirming ? (
        <ConfirmDialog
          open
          onOpenChange={(next) => {
            if (!next) setConfirming(false)
          }}
          tone="destructive"
          title={t('actions.rotateTitle', { name })}
          consequences={[
            t('actions.rotateNow'),
            t('actions.rotateClients'),
            t('actions.rotateNamed'),
          ]}
          confirmLabel={t('actions.rotateConfirm')}
          pendingLabel={t('actions.rotating')}
          pending={rotate.isPending}
          error={rotate.isError ? rotate.error.message : null}
          onConfirm={() => {
            rotate.mutate(name, {
              onSuccess: (res) => {
                setConfirming(false)
                setNewKey(res.api_key)
              },
            })
          }}
        />
      ) : null}
      {newKey ? (
        <ModelKeyRevealDialog
          modelName={name}
          apiKey={newKey}
          baseUrl={model.endpoint_url}
          onClose={() => {
            setNewKey(null)
          }}
        />
      ) : null}
    </>
  )
}

// ref: f98752bab7a4
