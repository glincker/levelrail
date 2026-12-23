import { useTranslation } from 'react-i18next'
import type { InstallKind } from '../lib/cliCommand'

/** ContainerNameHint explains the CONTAINER_NAME placeholder in docker commands. */
export function ContainerNameHint({ kind }: { kind?: InstallKind }) {
  const { t } = useTranslation('signIn')
  // Synology commands already carry the guide's container name.
  if (kind === 'synology') return null
  return (
    <p className="text-xs text-muted-foreground">{t('setup.containerName')}</p>
  )
}
