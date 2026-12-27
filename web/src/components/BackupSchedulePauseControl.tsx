import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { RoleGate } from '@/components/ui/RoleGate'
import { toast } from '@/components/ui/toast'

export interface SchedulePauseMutation {
  mutate: (
    paused: boolean,
    options: {
      onSuccess: () => void
      onError: (error: Error) => void
    },
  ) => void
  isPending: boolean
}

// Pause asks first because backups stop; resume is one click.
export function BackupSchedulePauseControl({
  paused,
  mutation,
}: Readonly<{
  paused: boolean
  mutation: SchedulePauseMutation
}>) {
  const { t } = useTranslation('dbBackupSetup')
  const [confirming, setConfirming] = useState(false)

  function setPaused(next: boolean) {
    mutation.mutate(next, {
      onSuccess: () => {
        setConfirming(false)
        toast.add({
          title: next ? t('pause.pausedToast') : t('pause.resumedToast'),
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({
          title: t('pause.failed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <>
      {paused ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription className="flex flex-wrap items-center justify-between gap-2">
            {t('pause.warning')}
            <RoleGate ability="write:sensitive">
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={mutation.isPending}
                onClick={() => {
                  setPaused(false)
                }}
              >
                {t('pause.resume')}
              </Button>
            </RoleGate>
          </AlertDescription>
        </Alert>
      ) : (
        <RoleGate ability="write:sensitive">
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => {
              setConfirming(true)
            }}
          >
            {t('pause.pause')}
          </Button>
        </RoleGate>
      )}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('pause.confirmTitle')}
        description={t('pause.confirmBody')}
        confirmLabel={t('pause.pause')}
        pending={mutation.isPending}
        onConfirm={() => {
          setPaused(true)
        }}
      />
    </>
  )
}

// ref: 371ad3fa28ac
