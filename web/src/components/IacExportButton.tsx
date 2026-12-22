import { useTranslation } from 'react-i18next'
import { CodeGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useExportIac } from '../queries/iac'
import { useIacExportDialog } from './useIacExportDialog'

type IacExportButtonProps =
  | { kind: 'app' | 'database' | 'node'; name: string; onExported?: undefined }
  | { kind?: undefined; name?: undefined; onExported: (yaml: string) => void }

// One-resource export. Env values stay as placeholders: a per-object copy
// never offers to include them.
export function IacExportButton(props: Readonly<IacExportButtonProps>) {
  const { kind, name, onExported } = props
  const { t } = useTranslation('settingsIac')
  const exportIac = useExportIac()
  const dialog = useIacExportDialog(kind, name)

  // Whole live state: hand the text to the caller (the Studio) instead of a dialog.
  if (onExported) {
    return (
      <>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={exportIac.isPending}
          onClick={() =>
            exportIac.mutate(
              { includeEnvValues: false },
              {
                onSuccess: (r) =>
                  onExported(r.files.map((f) => f.content).join('---\n')),
              },
            )
          }
        >
          <CodeGlassIcon className="size-4" aria-hidden="true" />
          {exportIac.isPending
            ? t('iacExport.running')
            : t('iacExport.studioButton')}
        </Button>
        {exportIac.error ? (
          <span role="alert" className="text-xs text-tone-danger">
            {exportIac.error.message}
          </span>
        ) : null}
      </>
    )
  }

  return (
    <>
      <Button type="button" variant="outline" size="sm" onClick={dialog.open}>
        <CodeGlassIcon className="size-4" aria-hidden="true" />
        {t('iacExport.button')}
      </Button>
      {dialog.element}
    </>
  )
}
