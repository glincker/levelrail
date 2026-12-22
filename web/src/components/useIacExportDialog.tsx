import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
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
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{t('iacExport.dialogTitle', { name })}</DialogTitle>
          <DialogDescription>
            {t('iacExport.dialogDescription')}
          </DialogDescription>
        </DialogHeader>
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
      </DialogContent>
    </Dialog>
  )

  return { open: openDialog, element }
}

// ref: 77b47f793abc
