import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { SettingsSection } from './settingsKit/SettingsSection'
import { SettingRow, SettingRows } from '@/components/ui/setting-row'
import { Badge } from '@/components/ui/badge'
import { useAuthEngineStatus } from '../queries/authEngine'

function Feature({ label, on }: { label: string; on: boolean }) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  return (
    <SettingRow title={label}>
      <Badge variant={on ? 'default' : 'outline'}>
        {on ? t('authEngine.available') : t('authEngine.unavailable')}
      </Badge>
    </SettingRow>
  )
}

export function AuthEngineCard() {
  const { t } = useTranslation(['settings', 'settingsSections'])
  const { data: status, isLoading } = useAuthEngineStatus()

  if (isLoading || !status) return null

  const available = [status.totp, status.passkeys, status.oauth].filter(
    Boolean,
  ).length

  return (
    <SettingsSection
      id="auth-engine"
      icon={
        <ShieldCheckGlassIcon
          className="text-tone-success"
          size="1.4em"
          aria-hidden="true"
        />
      }
      title={t('authEngine.title')}
      description={t('authEngine.description', {
        version: status.library_version,
      })}
      summary={t('securityPage.sections.authEngineSummary', {
        ns: 'settingsSections',
        count: available,
      })}
      keywords={t('securityPage.sections.authEngineKeywords', {
        ns: 'settingsSections',
      })}
    >
      <SettingRows>
        <Feature label={t('authEngine.totp')} on={status.totp} />
        <Feature label={t('authEngine.passkeys')} on={status.passkeys} />
        <Feature label={t('authEngine.oauth')} on={status.oauth} />
      </SettingRows>
    </SettingsSection>
  )
}
