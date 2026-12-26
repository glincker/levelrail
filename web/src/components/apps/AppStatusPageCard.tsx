import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Switch } from '@/components/ui/switch'
import {
  useAppStatusPage,
  useSetAppStatusPage,
} from '../../queries/appStatusPage'

/** Publishes or withdraws one app on the public status page. */
export function AppStatusPageCard({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('settingsKit')
  const status = useAppStatusPage(app)
  const set = useSetAppStatusPage(app)
  const [confirming, setConfirming] = useState(false)
  const id = useId()

  if (status.isPending) return null
  if (status.isError) {
    return (
      <section className="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-card p-3">
        <p role="alert" className="min-w-0 flex-1 basis-52 text-sm">
          {t('appStatus.loadFailed')}
        </p>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => void status.refetch()}
        >
          {t('healthPage.uptime.retry')}
        </Button>
      </section>
    )
  }
  const { enabled, page_enabled: pageEnabled } = status.data

  return (
    <section className="space-y-2 rounded-lg border border-border bg-card p-3">
      <div className="flex flex-wrap items-center gap-3">
        <label
          htmlFor={id}
          className="min-w-0 flex-1 basis-52 text-sm font-semibold"
        >
          {t('appStatus.label')}
        </label>
        <Switch
          id={id}
          checked={enabled}
          disabled={set.isPending}
          onCheckedChange={(next) => {
            set.reset()
            if (next) set.mutate(true)
            else setConfirming(true)
          }}
        />
      </div>
      {!pageEnabled ? (
        <div className="flex flex-wrap items-center gap-3">
          <p className="min-w-0 flex-1 basis-52 text-sm text-muted-foreground">
            {t('appStatus.pageOff')}
          </p>
          <Link
            to="/settings/status-page"
            className={buttonVariants({ variant: 'outline', size: 'sm' })}
          >
            {t('appStatus.openSettings')}
          </Link>
        </div>
      ) : null}
      {set.isError && !confirming ? (
        <p role="alert" className="text-sm text-tone-danger">
          {set.error.message}
        </p>
      ) : null}
      <ConfirmDialog
        open={confirming}
        onOpenChange={setConfirming}
        title={t('appStatus.withdrawTitle', { name: app })}
        description={t('appStatus.withdrawBody')}
        confirmLabel={t('appStatus.withdraw')}
        tone="destructive"
        pending={set.isPending}
        error={set.error?.message}
        onConfirm={() => {
          set.mutate(false, { onSuccess: () => setConfirming(false) })
        }}
      />
    </section>
  )
}

// ref: 8f7753f09abe
