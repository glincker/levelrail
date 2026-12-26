import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useDatabaseSleepActions } from '../../queries/databaseSleep'

/** Sleep for one idle database, confirmed because connections are not measured. */
export function CostIdleDatabaseSleep({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('costIdle')
  const { sleep } = useDatabaseSleepActions(name)
  const [open, setOpen] = useState(false)

  if (sleep.isSuccess) {
    return (
      <span role="status" className="text-foreground">
        {t('asleep')}
      </span>
    )
  }
  return (
    <>
      <Button
        size="sm"
        variant="outline"
        onClick={() => {
          sleep.reset()
          setOpen(true)
        }}
        aria-label={t('sleepLabel', { name })}
      >
        {t('sleep')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('confirmTitle', { name })}
        description={t('confirmBody')}
        confirmLabel={t('sleep')}
        pending={sleep.isPending}
        error={sleep.error?.message ?? null}
        onConfirm={() => {
          sleep.mutate(undefined, {
            onSuccess: () => {
              setOpen(false)
            },
          })
        }}
      />
    </>
  )
}

// ref: 3712fe931ec1
