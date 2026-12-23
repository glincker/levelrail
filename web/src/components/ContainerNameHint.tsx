import { useTranslation } from 'react-i18next'

/** ContainerNameHint explains the CONTAINER_NAME placeholder in docker commands. */
export function ContainerNameHint() {
  const { t } = useTranslation('signIn')
  return (
    <p className="text-xs text-muted-foreground">{t('setup.containerName')}</p>
  )
}
