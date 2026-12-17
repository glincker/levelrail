import { useTranslation } from 'react-i18next'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { SettingRow } from './settingsKit/SettingRow'
import { SettingsSection } from './settingsKit/SettingsSection'
import { CleanUpDockerDialog } from './CleanUpDockerDialog'

export function DockerCleanupFallbackCard() {
  const { t } = useTranslation('settings')
  return (
    <SettingsSection
      id="docker"
      icon={<LayersGlassIcon size="1.4em" />}
      title={t('general.sections.docker.title')}
      description={t('general.sections.docker.fallback')}
      summary={t('general.sections.docker.fallback')}
      keywords={t('general.sections.docker.keywords')}
    >
      <SettingRow
        label={t('general.sections.docker.cleanup')}
        hint={t('general.sections.docker.fallback')}
        control={<CleanUpDockerDialog />}
      />
    </SettingsSection>
  )
}
