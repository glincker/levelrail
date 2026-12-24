import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { useExportIac } from '../queries/iac'
import { IacExportView } from './IacExportView'

// The export dialog without a trigger, so a menu can open it too.
export function useIacExportDialog(
  kind: 'app' | 'database' | 'node' | undefined,
  name: string | undefined,
) {
  const { t } = useTranslation('settingsIac')
  const exportIac = useExportIac()
  const [open, setOpen] = useState(false)

  function openDialog() {
    if (!kind) return
    setOpen(true)
    exportIac.mutate({ [kind]: name, includeEnvValues: false })
  }

  const element = (
    <ModalShell open={open} onOpenChange={setOpen} size="md" focusBody>
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>{t('iacExport.dialogTitle', { name })}</DialogTitle>
          <DialogDescription>
            {t('iacExport.dialogDescription')}
          </DialogDescription>
        </ModalHeader>
        {exportIac.isPending ? (
          <p className="text-sm text-muted-foreground" role="status">
            {t('iacExport.loading')}
          </p>
        ) : null}
        {exportIac.error ? (
          <p role="alert" className="text-sm text-tone-danger">
            {exportIac.error.message}
          </p>
        ) : null}
        {exportIac.data && name ? (
          <IacExportView result={exportIac.data} fileName={name} />
        ) : null}
      </div>
    </ModalShell>
  )

  return { open: openDialog, element }
}

// ref: 77b47f793abc
