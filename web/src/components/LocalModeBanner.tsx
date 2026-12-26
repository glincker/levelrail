import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ComputerGlassIcon, RotateCcwGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useLocalMode, useResetLocalInstance } from '../queries/localMode'
import { ShellNotice } from '@/components/shell/banners/ShellNotice'

// Shown on every page of a local instance (the dev command), never on a real server.
export function LocalModeBanner() {
  const { t } = useTranslation('common')
  const { data } = useLocalMode()
  const reset = useResetLocalInstance()
  const [open, setOpen] = useState(false)

  if (!data?.enabled) return null

  return (
    <>
      <ShellNotice
        kind="localMode"
        tone="accent"
        icon={<ComputerGlassIcon />}
        text={
          data.host_label
            ? t('localMode.titleHost', { host: data.host_label })
            : t('localMode.title')
        }
        details={
          <>
            <p>{t('localMode.body')}</p>
            {data.data_dir ? (
              <p>
                {data.managed_vm
                  ? t('localMode.dataDirVm')
                  : t('localMode.dataDir')}{' '}
                <code className="text-xs break-all">{data.data_dir}</code>
              </p>
            ) : null}
            {data.data_dir &&
            !data.reset_supported &&
            data.reset_hint &&
            !data.managed_vm ? (
              <p>{t('localMode.resetUnavailable')}</p>
            ) : null}
            {data.reset_supported ? (
              <Button
                type="button"
                size="sm"
                variant="outline"
                onClick={() => {
                  reset.reset()
                  setOpen(true)
                }}
              >
                <RotateCcwGlassIcon className="size-5" aria-hidden="true" />
                {t('localMode.reset')}
              </Button>
            ) : null}
          </>
        }
      />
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
    </>
  )
}
