import { DownloadGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { formatEnvExport } from '../lib/envParse'
import { Button } from '@/components/ui/button'
import { downloadBlob } from '../lib/download'

// Downloads the saved variables as a .env file. Secret keys are written
// empty with a comment, their values never leave the server.
export function EnvExportButton({
  env,
  secretKeys,
  filename,
}: {
  env: Record<string, string>
  secretKeys: string[]
  filename: string
}) {
  const { t } = useTranslation('common')
  const handleClick = () => {
    const blob = new Blob([formatEnvExport(env, secretKeys)], {
      type: 'text/plain',
    })
    downloadBlob(filename, blob)
  }

  return (
    <Button type="button" variant="outline" size="sm" onClick={handleClick}>
      <DownloadGlassIcon size="1.4em" />
      {t('uiKit.exportEnv', { defaultValue: 'Export .env' })}
    </Button>
  )
}
