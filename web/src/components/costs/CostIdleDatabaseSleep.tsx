import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import {
  useDatabaseSleep,
  useDatabaseSleepActions,
} from '../../queries/databaseSleep'
import { Blocker } from '../sleep/DatabaseSleepCard'

// Mounted only while open, so eligibility is fetched for one database at a time.
function SleepConfirm({
  name,
  sleep,
  onOpenChange,
}: Readonly<{
  name: string
  sleep: ReturnType<typeof useDatabaseSleepActions>['sleep']
  onOpenChange: (open: boolean) => void
}>) {
  const { t } = useTranslation('costIdle')
  const { data, error } = useDatabaseSleep(name)
  return (
    <ConfirmDialog
      open
      onOpenChange={onOpenChange}
      title={t('confirmTitle', { name })}
      description={t('confirmBody')}
      confirmLabel={t('sleep')}
      pending={sleep.isPending}
      confirmDisabled={!data?.eligible}
      error={sleep.error?.message ?? null}
      onConfirm={() => {
        sleep.mutate(undefined, {
          onSuccess: () => {
            onOpenChange(false)
          },
        })
      }}
    >
      {!data ? (
        <p role="status" className="text-sm text-muted-foreground">
          {error ? t('checkFailed', { message: error.message }) : t('checking')}
        </p>
      ) : data.blockers.length > 0 ? (
        <div className="space-y-2">
          <p className="text-sm font-medium text-foreground">
            {t('blockersTitle')}
          </p>
          <ul className="space-y-2 border-l-2 border-border pl-3">
            {data.blockers.map((b) => (
              <Blocker key={b.code} blocker={b} />
            ))}
          </ul>
        </div>
      ) : null}
    </ConfirmDialog>
  )
}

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
      {open ? (
        <SleepConfirm name={name} sleep={sleep} onOpenChange={setOpen} />
      ) : null}
    </>
  )
}

// ref: 3712fe931ec1
