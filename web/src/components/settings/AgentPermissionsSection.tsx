import { useTranslation } from 'react-i18next'
import { BotGlassIcon } from '@thesvg/ui-react'
import { SettingRows } from '@/components/ui/setting-row'
import { useIsRoot } from '../../hooks/useIsRoot'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { SettingsSection } from '../settingsKit/SettingsSection'
import { RuntimeSettingRow } from './RuntimeSettingRow'
import { LoadError } from '../LoadError'

const KEYS = [
  'agent.write_scope',
  'agent.write_projects',
  'agent.destructive_approval',
] as const

// What agents may change, on top of the access mode above.
export function AgentPermissionsSection() {
  const { t } = useTranslation('settingsSections')
  const isRoot = useIsRoot()
  const query = useRuntimeSettings(KEYS)
  const settings = query.data?.settings ?? []
  const changed = settings.filter((s) => s.source === 'saved').length

  return (
    <SettingsSection
      id="permissions"
      icon={<BotGlassIcon size="1.4em" aria-hidden="true" />}
      title={t('aiControlPage.sections.permissions.title')}
      description={t('aiControlPage.sections.permissions.description')}
      modified={changed > 0}
      keywords="ai agent write scope projects destructive approval delete"
    >
      {query.error ? (
        <LoadError error={query.error} onRetry={() => void query.refetch()} />
      ) : null}
      <SettingRows>
        {settings.map((setting) => (
          <RuntimeSettingRow
            key={setting.key}
            setting={setting}
            canEdit={isRoot}
          />
        ))}
      </SettingRows>
    </SettingsSection>
  )
}
