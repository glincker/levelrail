import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { useInstallAddonFile } from '../../queries/addons'

/** Installs a signed .pack.json from this computer; the server checks the signature. */
export function InstallAddonDialog({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('addons')
  const id = useId()
  const [file, setFile] = useState<File | null>(null)
  const install = useInstallAddonFile()

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open && !install.isPending) onClose()
      }}
      size="sm"
      focusBody
    >
      <div className="grid gap-3">
        <ModalHeader>
          <DialogTitle>{t('file.title')}</DialogTitle>
          <DialogDescription>{t('file.description')}</DialogDescription>
        </ModalHeader>
        <label htmlFor={id} className="grid gap-1 text-sm">
          {t('file.label')}
          <input
            id={id}
            type="file"
            accept=".json"
            disabled={install.isPending}
            onChange={(e) => {
              install.reset()
              setFile(e.target.files?.[0] ?? null)
            }}
          />
        </label>
        {install.error ? (
          <p role="alert" className="text-sm break-words text-destructive">
            {install.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="outline"
            disabled={install.isPending}
            onClick={onClose}
          >
            {t('file.cancel')}
          </Button>
          <Button
            type="button"
            disabled={!file || install.isPending}
            onClick={() => {
              if (file) install.mutate(file, { onSuccess: onClose })
            }}
          >
            {install.isPending ? t('actions.installing') : t('actions.install')}
          </Button>
        </ModalFooter>
      </div>
    </ModalShell>
  )
}

// ref: 6485a67af79f
