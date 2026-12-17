import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ComputerGlassIcon, RotateCcwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useLocalMode, useResetLocalInstance } from '../queries/localMode'
import { Summary } from '@/components/ui/summary'

// Shown on every page of a local instance (the dev command), never on a real server.
export function LocalModeBanner() {
  const { t } = useTranslation('common')
  const { data } = useLocalMode()
  const reset = useResetLocalInstance()
  const [open, setOpen] = useState(false)

  if (!data?.enabled) return null

  return (
    <div
      role="status"
      className="mx-4 mt-2 flex flex-col gap-2 rounded-lg border border-tone-accent-border bg-tone-accent-soft p-3 text-tone-accent sm:flex-row sm:items-center sm:justify-between md:mx-6"
    >
      <div className="flex items-start gap-2">
        <ComputerGlassIcon
          className="mt-0.5 size-5 shrink-0"
          aria-hidden="true"
        />
        <div className="min-w-0 text-sm">
          <p className="font-medium">
            {data.host_label
              ? t('localMode.titleHost', { host: data.host_label })
              : t('localMode.title')}
          </p>
          <p className="text-foreground/80">{t('localMode.body')}</p>
          {data.data_dir ? (
            <details className="mt-1 text-foreground/80">
              <Summary className="pointer-coarse:min-h-10">
                {t('localMode.details')}
              </Summary>
              <p>
                {data.managed_vm
                  ? t('localMode.dataDirVm')
                  : t('localMode.dataDir')}{' '}
                <code className="text-xs break-all">{data.data_dir}</code>
              </p>
              {!data.reset_supported && data.reset_hint && !data.managed_vm ? (
                <p>{t('localMode.resetUnavailable')}</p>
              ) : null}
            </details>
          ) : null}
        </div>
      </div>
      {data.reset_supported ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="shrink-0"
          onClick={() => {
            reset.reset()
            setOpen(true)
          }}
        >
          <RotateCcwGlassIcon className="size-5" aria-hidden="true" />
          {t('localMode.reset')}
        </Button>
      ) : null}
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('localMode.dialog.title')}
        description={t('localMode.dialog.description')}
        consequences={[
          t('localMode.dialog.consequence1'),
          t('localMode.dialog.consequence2'),
        ]}
        confirmLabel={t('localMode.dialog.confirm')}
        pendingLabel={t('localMode.dialog.resetting')}
        cancelLabel={t('localMode.dialog.cancel')}
        tone="destructive"
        requireTyped="reset"
        pending={reset.isPending}
        error={
          reset.error ? reset.error.message || t('localMode.failed') : null
        }
        onConfirm={() =>
          reset.mutate(undefined, { onSuccess: () => setOpen(false) })
        }
      />
    </div>
  )
}
