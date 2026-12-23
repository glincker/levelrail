import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { SettingRow } from '../settingsKit/SettingRow'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { HelpLink } from '@/components/HelpLink'
import { RotateMasterKeyDialog } from '@/components/RotateMasterKeyDialog'

// Only rendered when status.secrets_configured: rotation needs a loaded
// master key, so the action would always fail without one. Children are the
// other key cards that share this section.
export function MasterKeyCard({ children }: { children?: ReactNode }) {
  const { t } = useTranslation(['settings', 'settingsSections'])
  return (
    <SettingsSection
      id="secrets"
      icon={<KeyGlassIcon size="1.4em" />}
      title={t('general.sections.secrets.title', { ns: 'settingsSections' })}
      summary={t('general.sections.secrets.summary', {
        ns: 'settingsSections',
      })}
      keywords={t('general.sections.secrets.keywords', {
        ns: 'settingsSections',
      })}
    >
      <SettingRow
        label={
          <span className="inline-flex items-center gap-1.5">
            {t('general.sections.secrets.masterKey', {
              ns: 'settingsSections',
            })}
            <HelpLink
              path="/master-key-rotation"
              label={t('general.sections.secrets.masterKeyGuide', {
                ns: 'settingsSections',
              })}
            />
          </span>
        }
        hint={t('general.sections.secrets.masterKeyHint', {
          ns: 'settingsSections',
        })}
        control={<RotateMasterKeyDialog />}
      />
      {children}
    </SettingsSection>
  )
}
