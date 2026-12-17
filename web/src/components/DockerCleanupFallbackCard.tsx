import { useTranslation } from 'react-i18next'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { SettingRow } from './settingsKit/SettingRow'
import { SettingsSection } from './settingsKit/SettingsSection'
import { CleanUpDockerDialog } from './CleanUpDockerDialog'

export function DockerCleanupFallbackCard() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  return (
    <SettingsSection
      id="docker"
      icon={<LayersGlassIcon size="1.4em" />}
      title={t('general.sections.docker.title', { ns: 'settingsSections' })}
      description={t('general.sections.docker.fallback', {
        ns: 'settingsSections',
      })}
      summary={t('general.sections.docker.fallback', {
        ns: 'settingsSections',
      })}
      keywords={t('general.sections.docker.keywords', {
        ns: 'settingsSections',
      })}
    >
      <SettingRow
        label={t('general.sections.docker.cleanup', { ns: 'settingsSections' })}
        hint={t('general.sections.docker.fallback', { ns: 'settingsSections' })}
        control={<CleanUpDockerDialog />}
      />
    </SettingsSection>
  )
}
