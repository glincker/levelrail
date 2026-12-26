import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { useCanWriteSensitive } from '@/hooks/useCanWriteSensitive'
import { useAppRotationPolicies, useRotateNow } from '@/queries/secretRotation'
import type { FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function RotateSecretAction({ feed }: FixActionProps) {
  const canWrite = useCanWriteSensitive()
  const app = feed.params?.app
  const secret = feed.params?.key
  if (!canWrite || !app || !secret) return null
  return <Rotate app={app} secret={secret} />
}

function Rotate({ app, secret }: { app: string; secret: string }) {
  const { t } = useTranslation('secretRotation')
  const { data } = useAppRotationPolicies(app)
  const rotate = useRotateNow(app)
  const refresh = useRefreshFeed()
  const [open, setOpen] = useState(false)
  const policy = data?.find((p) => p.key === secret)
  // The server refuses to generate a value for a manual policy.
  if (!policy?.auto_rotate) return null
  // The server only restarts in these states, it keeps the stored value.
  const retry =
    policy.state === 'restart_failed' || policy.state === 'restart_pending'

  return (
    <>
      <Button
        size="sm"
        writeAction
        onClick={() => {
          setOpen(true)
        }}
      >
        {retry ? t('actions.retry') : t('actions.rotateNow')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={(next) => {
          if (!next) rotate.reset()
          setOpen(next)
        }}
        title={t(retry ? 'retryConfirm.title' : 'confirm.title', {
          key: secret,
        })}
        description={t(
          retry ? 'retryConfirm.description' : 'confirm.description',
        )}
        consequences={
          retry
            ? [t('confirm.consequenceRestart')]
            : [
                t('confirm.consequenceRestart'),
                t('confirm.consequenceGrace', { key: secret }),
              ]
        }
        confirmLabel={retry ? t('actions.retry') : t('confirm.confirm')}
        pendingLabel={t(retry ? 'retryConfirm.pending' : 'confirm.pending')}
        pending={rotate.isPending}
        error={rotate.error?.message ?? null}
        onConfirm={() => {
          rotate.mutate(secret, {
            onSuccess: () => {
              setOpen(false)
              toast.add({
                title: retry
                  ? t('retryConfirm.done', { app })
                  : t('toast.rotated', { key: secret, app }),
                type: 'success',
              })
              refresh()
            },
          })
        }}
      />
    </>
  )
}

// ref: bb9ee45da39c
